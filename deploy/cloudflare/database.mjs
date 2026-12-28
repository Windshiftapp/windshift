import { DurableObject } from 'cloudflare:workers';
import { databaseBindings } from './transactions.mjs';

// Keep the SQLite preview in its own isolate. The object is private to
// one Go database pool. It has no persistent Windshift state outside D1.
export class DatabaseRuntime extends DurableObject {
  #binding = databaseBindings(this.env.DB);
  #step = null;
  #writing = false;

  async read(sql, args, options) {
    const rows = await this.#binding.DB.prepare(sql).bind(...args).raw(options);
    // One syscall/js string per scalar row avoids retaining thousands of
    // temporary JS references during board loads. Keep names, declared
    // types, binary values and non-finite numbers on the original path.
    if (options?.columnNames && rows.length > 64) {
      for (let i = 1; i < rows.length; i++) {
        if (rows[i].every(value => value === null || typeof value === 'string' || Number.isFinite(value))) {
          rows[i] = JSON.stringify(rows[i]);
        }
      }
    }
    return { rows, types: rows.columnTypes };
  }

  async write(step, sql, args) {
    if (this.#writing) throw new Error('Concurrent D1 writers');
    this.#writing = true;
    try {
      // Rotate after every successful statement in a transaction. If the
      // object restarts, or a reply goes missing, never interpret the next
      // statement as a new autocommit operation.
      if (step !== null && step !== this.#step) throw new Error('Lost D1 transaction');
      const writer = this.#binding.WRITER;
      if (step === null && this.#step) {
        // Go has a single writer. A fresh command means the previous
        // transaction was abandoned before its rollback reached us.
        await writer.prepare('ROLLBACK').bind().run();
        this.#step = null;
      }
      const end = sql === 'COMMIT' || sql === 'ROLLBACK';
      if (end && !step) throw new Error('Missing D1 transaction');
      if (end) this.#step = null;
      const { rows, meta } = await writer.prepare(sql).bind(...args).run();
      if (sql === 'BEGIN' || this.#step) this.#step = crypto.randomUUID();
      return { step: this.#step, rows, types: rows.columnTypes, meta };
    } finally {
      this.#writing = false;
    }
  }
}

export default {
  fetch() { return new Response(null, { status: 404 }); },
};
