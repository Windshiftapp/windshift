import { execFileSync } from 'node:child_process';
import { createHash, randomBytes } from 'node:crypto';
import { copyFileSync, existsSync, mkdirSync, mkdtempDisposableSync, mkdtempSync, readFileSync, writeFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { DatabaseSync } from 'node:sqlite';
import { parseArgs } from 'node:util';
import { Miniflare, Response, resolveLocalBindings } from 'miniflare';
import config, { database, models } from './cloudflare.config.ts';
import { binaries, databaseBinaries, databaseScripts, modelBinaries, modelScripts, scripts } from './modules.mjs';

const { entrypoint, assets, ...worker } = config.worker;
const { entrypoint: modelEntrypoint, ...modelWorker } = models;
const { entrypoint: databaseEntrypoint, ...databaseWorker } = database;

function manifest(mainModule, sources, wasmFiles) {
  const modules = {};
  for (const file of [mainModule, ...sources]) {
    modules[file] = { type: 'esm', contents: readFileSync(file, 'utf8') };
  }
  for (const wasm of wasmFiles) {
    modules[wasm] = { type: 'wasm', contents: readFileSync(wasm) };
  }
  return { mainModule, modules };
}

function localKey(state, file) {
  const key = resolve(state, file);
  if (!existsSync(key)) {
    writeFileSync(key, randomBytes(32).toString('base64url'), { flag: 'wx', mode: 0o600 });
  }
  const secret = readFileSync(key, 'utf8').trim();
  if (!/^[A-Za-z0-9_-]{43}$/.test(secret)) throw new Error('Invalid local key file ' + file);
  return secret;
}

function localBindings(state, origin, { mcp, codingAgent, hosts, emailRouting, policy }) {
  const bindings = resolveLocalBindings(worker.env, {
    workerName: worker.name,
    localEnv: {
      SESSION_SECRET: localKey(state, 'session-key'),
    },
    remoteBindings: false,
    logger: console,
  });
  return {
    ...bindings,
    LOCAL_ORIGIN: { type: 'text', value: origin },
    MCP_ENABLED: { type: 'text', value: String(mcp) },
    CODING_AGENT_ENABLED: { type: 'text', value: String(codingAgent) },
    SERVICE_HOSTS: { type: 'text', value: hosts.join(' ') },
    MAIL_DOMAIN: { type: 'text', value: emailRouting ? 'inbound.example.invalid' : '' },
    OPERATOR_POLICY: { type: 'text', value: policy },
  };
}

function outbound(services, allowHttps) {
  if (!allowHttps.length) {
    const service = {
      type: 'fetcher',
      handler(request) {
        const url = new URL(request.url);
        const target = url.protocol === 'https:' && services.get(url.host);
        return target ? target(request) : new Response(null, { status: 403 });
      },
    };
    return { hosts: Array.from(services.keys()), service, workers: [] };
  }
  if (services.size) throw new Error('Keep simulated services separate from external providers');
  const hosts = [...new Set(allowHttps.map(name => name.toLowerCase()))];
  for (const name of hosts) {
    const labels = name.split('.');
    if (name.length > 253 || labels.length < 2 ||
        labels.some(label => !/^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$/.test(label)) ||
        !/^[a-z]/.test(labels.at(-1)) || ['localhost', 'local', 'internal', 'lan'].includes(labels.at(-1)) ||
        new URL('https://' + name).hostname !== name) {
      throw new Error('--allow-https requires an exact DNS hostname without scheme, port or path');
    }
  }
  const name = worker.name + '-providers';
  const config = {
    name, compatibilityDate: worker.compatibilityDate, compatibilityFlags: worker.compatibilityFlags,
    manifest: {
      mainModule: 'provider.mjs',
      modules: { 'provider.mjs': { type: 'esm', contents: readFileSync('provider.mjs', 'utf8') } },
    },
    env: {
      HOSTS: { type: 'json', value: hosts },
      // Miniflare's default network allows private addresses. Restrict
      // destinations at DNS resolution and exclude transition prefixes.
      PUBLIC: {
        type: 'network', allow: ['public'], tlsOptions: { trustBrowserCas: true },
        deny: ['private', '0.0.0.0/8', '100.64.0.0/10', '169.254.0.0/16', '224.0.0.0/3',
          '::/96', '64:ff9b::/96', '64:ff9b:1::/48', '2002::/16', 'fe80::/10', 'ff00::/8'],
      },
    },
  };
  const dev = { outboundService: { type: 'fetcher', handler: () => new Response(null, { status: 403 }) } };
  return { hosts, service: { type: 'worker', worker: name }, workers: [{ config, dev }] };
}

// Miniflare supports scheduled events, but it does not supply a wall clock
// for Cron Triggers. Drive the private event without an HTTP test endpoint.
class LocalInstallation extends Miniflare {
  #lock;
  #pending;

  // The Workers, timers, permission caches and staging cleanup assume
  // one live installation per state directory. Use SQLite's file locking
  // across processes. The lock file stays empty and holds no app data.
  constructor(state, configure) {
    mkdirSync(state, { recursive: true, mode: 0o700 });
    const lock = new DatabaseSync(resolve(state, 'launcher.lock'), { timeout: 0 });
    try {
      lock.exec('BEGIN EXCLUSIVE');
    } catch (error) {
      lock.close();
      if (error.errcode !== 5) throw error; // SQLITE_BUSY
      throw new Error('Windshift is already running on ' + state +
        '. Stop it first or use --fresh and a different --port.');
    }
    try {
      super(configure());
      this.#lock = lock;
    } catch (error) {
      lock.close();
      throw error;
    }
  }

  #timer = setInterval(() => {
    this.#pending ??= this.#tick().catch(() => {
      console.error('Windshift scheduled event failed. The next tick will retry pending mail.');
    }).finally(() => { this.#pending = undefined; });
  }, 60_000).unref();

  async #tick() {
    const target = await this.getWorker(worker.name);
    const cron = worker.triggers.find(trigger => trigger.type === 'scheduled').schedule;
    const result = await target.scheduled({ scheduledTime: Date.now(), cron });
    if (result.outcome !== 'ok') throw new Error('Scheduled handler failed');
  }

  async dispose() {
    clearInterval(this.#timer);
    await this.#pending;
    try {
      await super.dispose();
    } finally {
      this.#lock?.close();
      this.#lock = undefined;
    }
  }
}

export function createSimulator({
  port = 8787, fresh = false, sample = true, localhost = false, https = false, stateName = sample ? 'state' : 'empty',
  mcp = false, codingAgent = false, services = new Map(), allowHttps = [], emailRouting = false, operatorPolicy, onShutdown,
} = {}) {
  const providers = outbound(services, allowHttps);
  if (!Number.isInteger(port) || port < 1 || port > 65535) throw new Error('Invalid local port');
  if (!/^[a-zA-Z0-9_-]+$/.test(stateName)) throw new Error('Invalid local state name');
  const versionFile = 'build/worker/release.json';
  if (![versionFile, ...binaries, ...modelBinaries, ...databaseBinaries].every(file => existsSync(file))) {
    throw new Error('Build the Workers first with npm run build');
  }
  const { version, initialData } = JSON.parse(readFileSync(versionFile, 'utf8'));
  if (!/^[a-f0-9]{64}$/.test(version)) throw new Error('Invalid Static Assets version');
  if (initialData && !/^[a-f0-9]{64}$/.test(initialData.digest)) throw new Error('Invalid initial data version');
  const directory = resolve('build/assets', version);
  if (!existsSync(resolve(directory, 'index.html'))) throw new Error('Missing Static Assets. Run npm run build');

  // Independent simultaneous launches must not rewrite each other's SQL.
  mkdirSync('.cloudflare', { recursive: true, mode: 0o700 });
  using migrations = mkdtempDisposableSync('.cloudflare/migrations-');
  const args = ['run', './schema', '--dir', migrations.path];
  if (operatorPolicy !== undefined) {
    if (!operatorPolicy) throw new Error('Missing operator policy file');
    args.push('--operator-policy', resolve(operatorPolicy));
  }
  const policy = execFileSync('go', args, { stdio: ['ignore', 'pipe', 'inherit'], encoding: 'utf8' }).trim();
  if (operatorPolicy && !policy) throw new Error('Missing validated operator policy');
  if (sample) {
    copyFileSync('board.sql', migrations.path + '/0002_board.sql');
    copyFileSync('board-link.sql', migrations.path + '/0005_board_link.sql');
  }
  copyFileSync('runtime.sql', migrations.path + '/0003_runtime.sql');
  copyFileSync('webhooks.sql', migrations.path + '/0004_webhooks.sql');
  copyFileSync('uploads.sql', migrations.path + '/0006_uploads.sql');
  const state = fresh ? mkdtempSync('.cloudflare/fresh-') : '.cloudflare/' + stateName;
  return new LocalInstallation(state, () => {
    console.log('Local D1 state:', state);
    if (initialData) {
      const file = 'build/data/' + initialData.digest + '.gz';
      if (createHash('sha256').update(readFileSync(file)).digest('hex') !== initialData.digest) {
        throw new Error('Initial data does not match the build. Run npm run build:compact');
      }
      execFileSync(process.execPath, [
        'node_modules/cf/bin/cf', 'r2', 'objects', 'put', 'go/' + initialData.digest,
        '--bucket-name', worker.env.RUNTIME_DATA.name, '--file', file, '--persist-to', state, '--local',
      ], { stdio: ['ignore', 'ignore', 'inherit'] });
    }
    execFileSync(process.execPath, [
      'node_modules/cf/bin/cf', 'd1', 'migrations', 'apply', worker.env.DB.id,
      '--dir', migrations.path, '--persist-to', state, '--local',
    ], { stdio: ['ignore', 'inherit', 'inherit'] });

    const scheme = https ? 'https:' : 'http:';
    const origin = new URL(scheme + '//' + (localhost ? 'localhost' : '127.0.0.1') + ':' + port).origin;
    const env = localBindings(state, origin, { mcp, codingAgent, hosts: providers.hosts, emailRouting, policy });
    if (allowHttps.length) console.log('External HTTPS enabled for:', providers.hosts.join(', '));
    // A private Miniflare binding, separate from the outbound HTTP services.
    // Complete the call before the launcher closes the calling installation.
    env.LIFECYCLE = {
      type: 'fetcher',
      handler(request, mf) {
        if (request.method !== 'POST' || request.url !== 'https://launcher.invalid/stop') {
          return new Response(null, { status: 403 });
        }
        setImmediate(onShutdown ?? (() => stopSimulator(mf, origin)));
        return new Response(null, { status: 204 });
      },
    };
    return {
      host: '127.0.0.1',
      port,
      https,
      cf: false,
      unsafeTriggerHandlers: emailRouting,
      enableDevRegistry: false,
      resourcePersistencePath: resolve(state, 'v3'),
      resourceTmpPath: resolve(state, 'tmp'),
      workers: [{
        config: {
          ...worker,
          env,
          assets: { ...assets, hasUserWorker: true, directory },
          manifest: manifest(entrypoint, scripts, binaries),
        },
        dev: { outboundService: providers.service },
      }, {
        config: {
          ...modelWorker,
          env: { SERVICE_HOSTS: env.SERVICE_HOSTS },
          manifest: manifest(modelEntrypoint, modelScripts, modelBinaries),
        },
        dev: { outboundService: providers.service },
      }, {
        config: {
          ...databaseWorker,
          env: { DB: env.DB },
          manifest: manifest(databaseEntrypoint, databaseScripts, databaseBinaries),
        },
        dev: { outboundService: { type: 'fetcher', handler: () => new Response(null, { status: 403 }) } },
      }, ...providers.workers],
    };
  });
}

async function stopSimulator(mf, origin) {
  let timeout;
  try {
    const namespace = await mf.getDurableObjectNamespace('INSTALLATIONS');
    const app = namespace.get(namespace.idFromName(origin));
    const drained = await Promise.race([
      app.shutdown(),
      new Promise(resolve => { timeout = setTimeout(() => resolve(false), 15000); }),
    ]);
    if (!drained) console.warn('Windshift did not finish draining before shutdown.');
  } finally {
    clearTimeout(timeout);
    await mf.dispose();
  }
}

if (import.meta.main) {
  const { values } = parseArgs({ options: {
    port: { type: 'string' }, 'operator-policy': { type: 'string' },
    'allow-https': { type: 'string', multiple: true },
    fresh: { type: 'boolean' }, empty: { type: 'boolean' }, localhost: { type: 'boolean' }, https: { type: 'boolean' },
    'email-routing': { type: 'boolean' }, mcp: { type: 'boolean' }, 'enable-coding-agent': { type: 'boolean' },
  } });
  const sample = !values.empty;
  const { localhost, 'email-routing': emailRouting } = values;
  const stopped = Promise.withResolvers();
  const mf = createSimulator({
    port: Number(values.port ?? 8787), fresh: values.fresh, sample, localhost, https: values.https, emailRouting,
    onShutdown: stopped.resolve,
    allowHttps: values['allow-https'],
    mcp: values.mcp, codingAgent: values['enable-coding-agent'], operatorPolicy: values['operator-policy'],
  });
  let url;
  try {
    url = new URL(await mf.ready);
    if (localhost) url.hostname = 'localhost';
    console.log('Windshift:', url.href);
    if (emailRouting) console.log('Local email test endpoint enabled. Use only with disposable data.');
    if (sample) {
      console.log('Editable board (setup or sign in):', new URL('/workspaces/1/board', url).href);
      console.log('Manage users:', new URL('/admin/users', url).href);
      console.log('Read-only public board:', new URL('/board/cloudflare', url).href);
    }
    process.once('SIGINT', stopped.resolve);
    process.once('SIGTERM', stopped.resolve);
    await stopped.promise;
  } finally {
    if (url) await stopSimulator(mf, url.origin);
    else await mf.dispose();
  }
}
