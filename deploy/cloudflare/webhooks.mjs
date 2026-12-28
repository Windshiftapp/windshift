// D1 owns the pending automatic events. Only opaque keys go to Queues.
// Acknowledged events have no row. Concurrent deliveries in one installation
// share a single promise, including during startup recovery.
export class WebhookQueue {
  #waiting = [];
  #active = new Map();
  #completed = new Set();

  constructor(ctx, env) {
    this.ctx = ctx;
    this.db = env.DB;
    this.queue = env.WEBHOOKS;
  }

  async initialize() {
    const pending = await this.db.prepare('SELECT count(*) AS n FROM windshift_webhooks').first('n');
    if (pending) this.ctx.waitUntil(this.recover().catch(() => this.retryLater()));
    return pending;
  }

  async store(payload, complete) {
    const id = crypto.randomUUID();
    try {
      await this.db.prepare('INSERT INTO windshift_webhooks (id, payload) VALUES (?, ?)')
        .bind(id, payload).run();
    } catch {
      // The write may have committed before the binding failed. Confirm
      // the original ID without republishing the event under a new ID.
      const found = await this.db.prepare('SELECT 1 FROM windshift_webhooks WHERE id = ?')
        .bind(id).first().catch(() => null);
      if (!found) {
        complete(false);
        return;
      }
    }
    this.#waiting.push(id);
    if (this.#waiting.length === 1) this.ctx.waitUntil(this.#flush());
    complete(true);
  }

  async #flush() {
    // Coalesce notifications from bulk HTTP operations. Every record is
    // already durable, even if the object exits before this timer fires.
    await new Promise(resolve => setTimeout(resolve, 25));
    const ids = this.#waiting;
    this.#waiting = [];
    for (let i = 0; i < ids.length; i += 100) {
      await this.#notify(ids.slice(i, i + 100));
    }
  }

  async #notify(ids) {
    try {
      await this.queue.sendBatch(ids.map(body => ({ body, contentType: 'text' })));
    } catch {
      console.error('Could not notify the webhook queue. Events remain in D1.');
      await this.retryLater();
    }
  }

  async retryLater() {
    if (await this.ctx.storage.getAlarm() === null) {
      await this.ctx.storage.setAlarm(Date.now() + 30_000);
    }
  }

  async recover() {
    let cursor = '';
    for (;;) {
      const { results } = await this.db.prepare(
        'SELECT id FROM windshift_webhooks WHERE id > ? ORDER BY id LIMIT 100'
      ).bind(cursor).all();
      if (!results.length) return;
      await this.#notify(results.map(row => row.id));
      if (results.length < 100) return;
      cursor = results.at(-1).id;
    }
  }

  deliver(id, run) {
    if (this.#active.has(id)) return this.#active.get(id);
    const pending = this.#dispatch(id, run).finally(() => this.#active.delete(id));
    this.#active.set(id, pending);
    return pending;
  }

  async #dispatch(id, run) {
    // If only the acknowledgement failed, retry the delete without running
    // the external side effect again. Eviction still permits redelivery.
    if (!this.#completed.has(id)) {
      const payload = await this.db.prepare('SELECT payload FROM windshift_webhooks WHERE id = ?')
        .bind(id).first('payload');
      if (payload === null) return;
      if (!await run(payload)) throw new Error('Webhook workers are busy');
      this.#completed.add(id);
    }
    await this.db.prepare('DELETE FROM windshift_webhooks WHERE id = ?').bind(id).run();
    this.#completed.delete(id);
  }
}
