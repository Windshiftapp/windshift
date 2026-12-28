import { startGo } from './go.mjs';
import { DurableObject } from 'cloudflare:workers';
import { EmailMessage } from 'cloudflare:email';
import fs from 'node:fs';
import path from 'node:path';
import { createRuntimeContext, initialData, loadModule } from './build/worker/runtime.mjs';
import { databaseClient } from './database-client.mjs';
import { WebhookQueue } from './webhooks.mjs';

// Go's js/wasm syscalls use these globals. Keep wasm_exec's console shim,
// and use the Workers virtual filesystem for upload and import staging.
const stdio = globalThis.fs;
// Go's js/wasm syscalls pass null for sequential reads. workerd's fs.read
// requires an explicit non-negative position, even on a regular file.
const positions = new Map();
function fileIO(op, fd, buffer, offset, length, position, callback) {
  if (position != null) return op(fd, buffer, offset, length, position, callback);
  const start = positions.get(fd) ?? 0;
  return op(fd, buffer, offset, length, start, (err, n, bytes) => {
    if (!err) positions.set(fd, start + n);
    callback(err, n, bytes);
  });
}
globalThis.fs = {
  ...fs,
  close(fd, callback) {
    positions.delete(fd);
    return fs.close(fd, callback);
  },
  read(fd, ...args) {
    return fileIO(fs.read, fd, ...args);
  },
  write(fd, ...args) {
    return fd === 1 || fd === 2 ? stdio.write(fd, ...args) : fileIO(fs.write, fd, ...args);
  },
  writeSync(fd, ...args) {
    return fd === 1 || fd === 2 ? stdio.writeSync(fd, ...args) : fs.writeSync(fd, ...args);
  },
};
globalThis.path = path;

function responseStream(read, size) {
  let finished = false;
  function finish() {
    if (finished) return;
    finished = true;
    read(); // close the pipe and release the Go callback
  }
  const body = new ReadableStream({
    // A byte stream takes ownership of each fresh Go response buffer.
    type: 'bytes',
    async pull(controller) {
      try {
        while (!finished) {
          const chunk = await new Promise(read);
          if (finished) return;
          if (chunk === null) {
            finish();
            controller.close();
            controller.byobRequest?.respond(0);
            return;
          }
          if (chunk.byteLength) {
            controller.enqueue(chunk);
            return;
          }
        }
      } catch (error) {
        if (!finished) {
          finish();
          controller.error(error);
        }
      }
    },
    cancel: finish,
  });
  if (size < 0) return body;
  const stream = new FixedLengthStream(size);
  // pipeTo forwards cancellation to the source and errors to the response.
  body.pipeTo(stream.writable).catch(finish);
  return stream.readable;
}

// The local send-email binding captures MIME in Miniflare. Preserve threading
// headers and supply the Message-ID required for plain transactional emails.
async function captureEmail(binding, from, to, raw, complete) {
  let id;
  try {
    const headers = raw.slice(0, raw.indexOf('\r\n\r\n'));
    if (!/^message-id:/im.test(headers)) {
      raw = 'Message-ID: <' + crypto.randomUUID() + '@mail.example.invalid>\r\n' + raw;
    }
    const result = await binding.send(new EmailMessage(from, to, raw));
    id = result.messageId;
  } catch {
    // Never include the message or its one-time links in diagnostics.
    id = '';
  }
  complete(id);
}

// Private RPC. Use one stub for both calls so a cancellation cannot overtake
// its generation request. Never log the payload or provider reply.
function modelCall(namespace, origin, payload, complete) {
  const service = namespace.getByName(origin);
  const id = crypto.randomUUID();
  service.generate(id, payload).then(complete, () => complete(null));
  return () => service.cancel(id).catch(() => {});
}

// If authentication rejects a form before reading it, closing the local
// HTTP/1.1 connection with a pending upload can truncate the error reply.
// Discard at most the default file limit plus framing, with a deadline.
async function discardRejectedUpload(request, response) {
  if (response.status < 400 || !request.body || request.bodyUsed || request.body.locked ||
      !/^multipart\/form-data\s*;/i.test(request.headers.get('content-type'))) return;
  let remaining = 51 * 1024 * 1024;
  if (Number(request.headers.get('content-length')) > remaining) return;
  const sink = new WritableStream({
    write(chunk) {
      remaining -= chunk.byteLength;
      if (remaining < 0) throw new Error('Upload exceeds discard limit');
    },
  });
  try {
    await request.body.pipeTo(sink, { signal: AbortSignal.timeout(5000) });
  } catch {
    // A disconnect or timeout must not replace the authorization error.
  }
}

// Only one Installation owns this bucket. Before accepting requests,
// release temporary objects left behind by an interrupted Go instance.
// CSV import drafts in the same bucket can survive many restarts.
async function recoverAttachments(bucket) {
  let cursor;
  do {
    const page = await bucket.list({
      prefix: 'attachment-staging/', include: ['customMetadata'], limit: 250, cursor,
    });
    const temporary = page.objects
      .filter(object => object.customMetadata?.windshift === 'temporary-attachment')
      .map(object => object.key);
    if (temporary.length) await bucket.delete(temporary);
    cursor = page.truncated ? page.cursor : undefined;
  } while (cursor);
}

// Only generated keys are eligible. Require an exact reservation marker
// on the object as well as the absence of a reference in attachments.
function validUploadKeys(file, thumb) {
  const match = /^((?:(?:items|pages|test_cases|test_results)\/[1-9][0-9]*|(?:workspace_|team_|customer_)?avatars|(?:workspace|portal)_backgrounds|(?:portal|form|hub|theme)_logos)\/[0-9a-f]{32})(?:\.[^/\\]*)?$/.exec(file);
  if (match) return thumb === match[1] + '.thumb.jpg';

  // Mail and Jira use UUID-prefixed keys. Imported previews have their
  // own UUID and can also be added to a previously imported attachment.
  const uuid = /^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/;
  const preview = key => key.endsWith('.thumb.jpg') && uuid.test(key.slice(0, -10));
  if (preview(file)) return thumb === '';
  const single = /^(?:items\/[1-9][0-9]*|avatars)\/([^/\\]{36})(?:\.[^/\\]*)?$/.exec(file);
  if (single) return uuid.test(single[1]) && thumb === '';
  return uuid.test(file.slice(0, 36)) && /^_[^/\\]+$/.test(file.slice(36)) && preview(thumb);
}

async function recoverUploads(db, bucket) {
  if (!await db.prepare('SELECT 1 FROM windshift_uploads LIMIT 1').first()) return;
  // The installation owns this database. Claim abandoned reservations
  // and invalidate the previous writer's preview in one D1 commit.
  await db.batch([
    db.prepare('UPDATE windshift_uploads SET claimed = 1 WHERE claimed = 0'),
    db.prepare('UPDATE windshift_d1 SET revision = revision + 1 WHERE id = 1'),
  ]);
  const page = db.prepare(`SELECT u.id, u.file_path, u.thumbnail_path,
      EXISTS (SELECT 1 FROM attachments a
        WHERE a.file_path = u.file_path OR a.thumbnail_path = u.file_path) AS keep_file,
      u.thumbnail_path <> '' AND EXISTS (SELECT 1 FROM attachments a
        WHERE a.file_path = u.thumbnail_path OR a.thumbnail_path = u.thumbnail_path) AS keep_thumb
    FROM windshift_uploads u WHERE u.claimed = 1 AND u.id > ? ORDER BY u.id LIMIT 40`);
  const release = db.prepare(`DELETE FROM windshift_uploads
    WHERE claimed = 1 AND id IN (SELECT value FROM json_each(?))`);
  let cursor = '';
  for (;;) {
    const { results } = await page.bind(cursor).all();
    const finished = [];
    const remove = [];
    for (const row of results) {
      const { id, file_path: file, thumbnail_path: thumb } = row;
      cursor = id;
      if (!id || !validUploadKeys(file, thumb)) {
        console.warn('Skipped unexpected attachment reservation');
        continue;
      }
      for (const key of [!row.keep_file && file, !row.keep_thumb && thumb]) {
        if (!key) continue;
        const object = await bucket.head(key);
        if (object?.customMetadata?.windshiftUpload === id) remove.push(key);
      }
      finished.push(id);
    }
    if (remove.length) await bucket.delete(remove);
    if (finished.length) await release.bind(JSON.stringify(finished)).run();
    if (results.length < 40) return;
  }
}

class MissingRuntimeData extends Error {}

// Only data goes through R2. The trusted digest comes from the precompiled
// build, never from the object. Inflate into the module's existing memory.
async function restoreMemory(bucket, memory) {
  try {
    if (memory.buffer.byteLength !== initialData.memory) throw new Error();
    const object = await bucket.get('go/' + initialData.digest);
    if (!object || object.size !== initialData.size) {
      await object?.body.cancel();
      throw new Error();
    }
    const bytes = await object.arrayBuffer();
    const digest = new Uint8Array(await crypto.subtle.digest('SHA-256', bytes));
    if (digest.toHex() !== initialData.digest) throw new Error();
    const output = new Uint8Array(memory.buffer);
    let offset = 0;
    const stream = new Response(bytes).body.pipeThrough(new DecompressionStream('gzip'));
    for await (const chunk of stream) {
      output.set(chunk, offset);
      offset += chunk.byteLength;
    }
    if (offset !== output.byteLength) throw new Error();
  } catch {
    throw new MissingRuntimeData('Unable to restore initial Go memory. Check the RUNTIME_DATA binding and build.');
  }
}

async function start(env, url, webhooks, onExit) {
  const binding = {};
  await recoverAttachments(env.IMPORTS).catch(() => console.warn('Could not clean up temporary attachment uploads'));
  await recoverUploads(env.DB, env.ATTACHMENTS).catch(() => console.warn('Attachment recovery deferred to next startup'));
  const pending = await webhooks.initialize();
  const runtime = createRuntimeContext({
    binding,
    env: {
      ...databaseClient(env.DATABASE), ASSETS: env.ASSETS, ATTACHMENTS: env.ATTACHMENTS, IMPORTS: env.IMPORTS,
      PLUGINS: env.PLUGINS,
      SERVICE_HOSTS: env.SERVICE_HOSTS,
      MODEL_CALL: modelCall.bind(null, env.MODELS, env.LOCAL_ORIGIN),
      OPERATOR_POLICY: env.OPERATOR_POLICY,
      MAIL_DOMAIN: env.MAIL_DOMAIN,
      CAPTURE_EMAIL: captureEmail.bind(null, env.EMAIL),
      STORE_WEBHOOK: webhooks.store.bind(webhooks),
      PENDING_WEBHOOKS: pending,
      STOP_LOCAL: () => env.LIFECYCLE.fetch('https://launcher.invalid/stop', { method: 'POST' })
        .catch(() => console.error('Could not signal the local launcher')),
    },
  });
  runtime.responseStream = responseStream;
  const settings = {
    // Board pages can contain 1,000 hydrated items. Wasm cannot shrink
    // its linear memory again after a temporary allocation burst.
    GOGC: '32',
    SESSION_SECRET: env.SESSION_SECRET,
    PORT: url.port,
    BASE_URL: url.origin,
    ALLOWED_HOSTS: url.hostname,
    ALLOW_LOCAL_CONNECTIONS: 'false',
    MCP_ENABLED: env.MCP_ENABLED,
    CODING_AGENT_ENABLED: env.CODING_AGENT_ENABLED,
    PLUGIN_DIR: '/tmp/plugins',
    TMPDIR: '/tmp',
  };
  const initialize = initialData ? memory => restoreMemory(env.RUNTIME_DATA, memory) : undefined;
  return startGo(await loadModule(), runtime, settings, onExit, initialize);
}

// A Windshift installation shares a single SQLite writer and event engine.
// A Durable Object gives their asynchronous work an installation lifetime.
// D1 holds the data, including the setup marker and session records.
export class Installation extends DurableObject {
  #webhooks = new WebhookQueue(this.ctx, this.env);
  #mail;

  // The launcher invokes this private RPC on Ctrl+C or an admin shutdown.
  // A request to stop an unused installation should not start the server.
  async shutdown() {
    if (!this.application) return true;
    return this.draining ??= Promise.all([this.application, this.#mail]).then(([app]) =>
      new Promise(resolve => app.shutdown(resolve)));
  }

  #getApplication() {
    // A failed startup must not poison later requests. If a running Go
    // instance exits, reset the object and fail in-flight requests. Never
    // automatically replay a request that might already have committed.
    return this.application ??= start(this.env, new URL(this.env.LOCAL_ORIGIN), this.#webhooks, () => {
      this.ctx.abort('Windshift runtime exited');
    }).catch(error => {
      this.application = undefined;
      throw error;
    });
  }

  async alarm() {
    await this.#webhooks.recover();
  }

  async drainOutbox(scheduledTime) {
    if (this.draining) return;
    return this.#mail ??= this.#runOutbox(scheduledTime).finally(() => { this.#mail = undefined; });
  }

  async #runOutbox(scheduledTime) {
    if (await this.ctx.storage.get('lastOutboxTick') === scheduledTime) return;
    const app = await this.#getApplication();
    await new Promise(resolve => app.drainOutbox(resolve));
    await this.ctx.storage.put('lastOutboxTick', scheduledTime);
  }

  async deliverWebhook(id) {
    if (this.draining) throw new Error('Installation is shutting down');
    const app = await this.#getApplication();
    try {
      await this.#webhooks.deliver(id, payload => new Promise(done => app.deliverWebhook(id, payload, done)));
    } catch (error) {
      await this.#webhooks.retryLater();
      throw error;
    }
  }

  async receiveMail(intake, raw) {
    if (this.draining) return 'retry';
    const app = await this.#getApplication();
    return new Promise(resolve => app.receiveMail(intake, raw, resolve));
  }

  async fetch(request) {
    if (this.draining) return new Response(null, { status: 503 });
    let app;
    try {
      app = await this.#getApplication();
    } catch (error) {
      if (!(error instanceof MissingRuntimeData)) throw error;
      console.error(error.message);
      return new Response('Windshift startup failed', { status: 503, headers: { 'cache-control': 'no-store' } });
    }
    const headers = new Headers(request.headers);
    // Compression is handled by workerd, after the Go response stream.
    headers.delete('accept-encoding');
    const incoming = new Request(request, { headers });
    const response = await app.handleRequest(incoming);
    await discardRejectedUpload(incoming, response);
    return response;
  }
}

export default {
  async scheduled(controller, env) {
    const setup = await env.DB.prepare("SELECT value FROM system_settings WHERE key = 'setup_completed'").first('value');
    if (setup === 'true') await env.INSTALLATIONS.getByName(env.LOCAL_ORIGIN).drainOutbox(controller.scheduledTime);
  },

  async queue(batch, env) {
    const app = env.INSTALLATIONS.getByName(env.LOCAL_ORIGIN);
    await Promise.all(batch.messages.map(async message => {
      try {
        await app.deliverWebhook(message.body);
        message.ack();
      } catch {
        message.retry();
      }
    }));
  },

  async email(message, env) {
    const intake = /^intake-([1-9][0-9]{0,9})@([^@]+)$/.exec(message.to.toLowerCase());
    if (!intake || !env.MAIL_DOMAIN || intake[2] !== env.MAIL_DOMAIN) {
      return message.setReject('Unknown intake');
    }
    if (message.rawSize > 20 * 1024 * 1024) return message.setReject('Message too large');
    const raw = new Uint8Array(await new Response(message.raw).arrayBuffer());
    const app = env.INSTALLATIONS.getByName(env.LOCAL_ORIGIN);
    const result = await app.receiveMail(Number(intake[1]), raw);
    if (result === 'retry') throw new Error('Mail processing did not complete');
    if (result) message.setReject(result);
  },

  async fetch(request, env) {
    const url = new URL(request.url);
    if (url.origin !== env.LOCAL_ORIGIN) return new Response(null, { status: 403 });
    return env.INSTALLATIONS.getByName(url.origin).fetch(request, { signal: request.signal });
  },
};
