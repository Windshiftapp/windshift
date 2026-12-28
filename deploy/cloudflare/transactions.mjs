import { t as initSQLite } from './build/worker/sqlite.mjs';
import { declarations, populate, preparePreview, revisionSQL, undoImports } from './snapshot.mjs';
import module from './build/worker/sqlite.wasm';

// The scratch database exists only in memory. No browser storage or network VFS.
globalThis.sqlite3ApiConfig = {
  disable: { vfs: { kvvfs: true, opfs: true, 'opfs-vfs': true, 'opfs-sahpool': true, 'opfs-wl': true } },
};
let library;
function sqlite() {
  return library ??= initSQLite({
    instantiateWasm(imports, ready) {
      ready(new WebAssembly.Instance(module, imports));
    },
  });
}

// DDL must also update the scratch schema. Unlike a row mutation, it
// leaves changes() and last_insert_rowid() set to an unrelated earlier write.
const schemaDDL = /^\s*(?:(?:CREATE|DROP)\s+(?:UNIQUE\s+)?INDEX|(?:CREATE|ALTER)\s+TABLE)\b/i;

// D1 accepts 100 bindings per statement. Windshift builds longer lists for
// board pages, permission checks and bulk edits. Keep values out of the SQL:
// turn lists into json_each subqueries and other scalars into JSON lookups.
// Skip literals, quoted identifiers and comments when counting placeholders.
const parameter = /'(?:[^']|'')*'|"(?:[^"]|"")*"|`[^`]*`|\[[^\]]*\]|--[^\n]*|\/\*[\s\S]*?\*\/|\bIN\s*\(\s*\?(?:\s*,\s*\?)+\s*\)|\?\d*/gi;

// Keep multi-row inserts (notably domain events) under D1's SQL byte limit.
// Match only repeated, identical row templates with no bindings outside VALUES.
// WHERE true disambiguates a possible ON CONFLICT from a SELECT join clause.
const insertRows = /^(\s*INSERT\s+(?:OR\s+IGNORE\s+)?INTO\s+\w+\s*\([\w,\s]+\)\s+)VALUES\s*\(([\d?,\s]+)\)(?:\s*,\s*\(\2\))+(\s*(?:(?:ON\s+CONFLICT|RETURNING)\b[^?]*)?;?\s*)$/i;

function bind(d1, sql, args) {
  if (args.length <= 100) return d1.prepare(sql).bind(...args);
  const insert = insertRows.exec(sql);
  if (insert && !args.some(ArrayBuffer.isView)) {
    const [, prefix, template, suffix] = insert;
    let width = 0;
    const columns = template.replace(/\?/g, () => 'json_extract(value, \'$[' + width++ + ']\')');
    if (!width || args.length !== sql.match(/\?/g).length) throw new Error('D1 insert parameter count mismatch');
    const rows = [];
    for (let i = 0; i < args.length; i += width) rows.push(args.slice(i, i + width));
    return d1.prepare(prefix + 'SELECT ' + columns + ' FROM json_each(?) WHERE true ' + suffix)
      .bind(JSON.stringify(rows));
  }
  const packed = [];
  const params = [null];
  let index = 0;
  const path = value => "'$[" + (packed.push(value) - 1) + "]'";
  const query = sql.replace(parameter, token => {
    if (/^in/i.test(token)) {
      const count = token.match(/\?/g).length;
      const list = args.slice(index, index + count);
      if (list.some(ArrayBuffer.isView)) throw new Error('D1 cannot pack binary IN lists');
      index += count;
      return 'IN (SELECT value FROM json_each(?1, ' + path(list) + '))';
    }
    if (!token.startsWith('?')) return token;
    if (token !== '?') throw new Error('D1 batch requires anonymous parameters');
    const value = args[index++];
    if (ArrayBuffer.isView(value)) return '?' + params.push(value);
    return 'json_extract(?1, ' + path(value) + ')';
  });
  if (index !== args.length) throw new Error('D1 batch parameter count mismatch');
  params[0] = JSON.stringify(packed);
  return d1.prepare(query).bind(...params);
}

// D1's raw rows carry names only. The native SQLite driver uses declared
// types, preserving both date aliases and explicit casts to text.
function columnTypes(capi, stmt) {
  return Array.from({ length: stmt.columnCount }, (_, i) =>
    (capi.sqlite3_column_decltype(stmt.pointer, i) || '').toUpperCase());
}

const empty = { meta: { last_row_id: 0, changes: 0 }, rows: [] };
// Outside D1's exact integer range, so no supported ID can equal the marker.
const noInsert = -(1n << 63n);

// Go's single database/sql writer owns this binding. Inside a transaction,
// repositories see pending writes, generated IDs and constraints synchronously.
// D1 is authoritative. No write is acknowledged until the atomic batch succeeds.
export function databaseBindings(d1) {
  let state;
  let loading;
  let batch;
  let savepoints;

  async function schema() {
    if (!state) {
      loading ??= sqlite().then(lib => declarations(d1, lib)).finally(() => { loading = undefined; });
      state = await loading;
    }
    return state;
  }

  // D1 limits LIKE and GLOB patterns to 50 UTF-8 bytes, including the
  // wildcards. Preserve SQLite's case folding, ESCAPE and wildcard rules.
  // Only reuse the preview when it contains the committed D1 revision.
  // A concurrent writer's uncommitted changes must never reach a reader.
  async function longPatternQuery(sql, args, options) {
    const revision = await d1.prepare(revisionSQL).first('revision');
    const current = !batch && !state?.unloaded?.size && state?.revision != null && state.revision === revision;
    const preview = current ? state : await populate(d1, await declarations(d1, await sqlite()));
    try {
      const stmt = current ? preview.db.prepare(sql) : await preparePreview(d1, preview, sql);
      try {
        if (args.length) stmt.bind(args);
        const rows = options?.columnNames ? [stmt.getColumnNames([])] : [];
        while (stmt.step()) rows.push(stmt.get([]));
        return rows;
      } finally {
        stmt.finalize();
      }
    } finally {
      if (!current) preview.db.close();
    }
  }

  async function query(sql, args, options) {
    if (sql === revisionSQL) return bind(d1, sql, args).raw(options);
    const { db, capi } = await schema();
    const stmt = db.prepare(sql);
    let types;
    try {
      if (!capi.sqlite3_stmt_readonly(stmt.pointer)) throw new Error('D1 read-only connection');
      types = columnTypes(capi, stmt);
    } finally {
      stmt.finalize();
    }
    return read(sql, args, options, types);
  }

  async function read(sql, args, options, types) {
    let rows;
    try {
      rows = await bind(d1, sql, args).raw(options);
    } catch (error) {
      if (!error.message?.includes('LIKE or GLOB pattern too complex')) throw error;
      rows = await longPatternQuery(sql, args, options);
    }
    rows.columnTypes = types;
    return rows;
  }

  async function begin() {
    if (batch) throw new Error('Nested D1 transaction');
    if (state?.revision != null && state.revision !== await d1.prepare(revisionSQL).first('revision')) {
      state.db.close();
      state = undefined;
    }
    await schema();
    if (state.revision === null) {
      try {
        await populate(d1, state);
      } catch (error) {
        state = undefined;
        throw error;
      }
    }
    state.db.exec('BEGIN');
    batch = [];
    savepoints = [];
  }

  function rollback() {
    state.db.exec('ROLLBACK');
    undoImports(state, 0);
    batch = undefined;
  }

  // A missing revision or stale preview violates the CHECK constraint.
  // A single statement with no preview can use D1's current revision.
  function advance(expected) {
    return d1.prepare(`INSERT INTO windshift_d1 (id, revision)
      VALUES (1, COALESCE((SELECT revision + 1 FROM windshift_d1
        WHERE id = 1 AND (?1 IS NULL OR revision = ?1)), -1))
      ON CONFLICT(id) DO UPDATE SET revision = excluded.revision`).bind(expected);
  }

  // Until an interactive transaction needs a scratch copy, execute individual
  // writes once on D1. Read SQLite's counters before advancing the revision,
  // since D1's aggregate change count can include triggers and cascades.
  async function single(sql, args) {
    const { db, capi } = await schema();
    const stmt = db.prepare(sql);
    let names, types, readOnly;
    try {
      readOnly = capi.sqlite3_stmt_readonly(stmt.pointer);
      if (!readOnly) names = stmt.columnCount ? stmt.getColumnNames([]) : [];
      types = columnTypes(capi, stmt);
    } finally {
      stmt.finalize();
    }
    if (readOnly) {
      return { rows: await read(sql, args, { columnNames: true }, types), meta: empty.meta };
    }
    // D1 batches return objects. Preserve duplicate output columns through
    // the existing positional preview path instead of dropping a value.
    if (new Set(names).size !== names.length) return null;
    const [write, counters] = await d1.batch([
      bind(d1, sql, args),
      d1.prepare('SELECT changes() AS changes, last_insert_rowid() AS last_row_id'),
      advance(null),
    ]);
    const rows = names.length ? [names] : [];
    for (const row of write.results) rows.push(names.map(name => row[name]));
    rows.columnTypes = types;
    return { rows, meta: counters.results[0] };
  }

  async function commit() {
    try {
      if (batch.length) {
        await d1.batch([advance(state.revision), ...batch]);
        state.revision++;
      }
      state.db.exec('COMMIT');
      state.hydrated.length = 0;
    } catch (error) {
      state.db.close();
      state = undefined;
      throw error;
    } finally {
      batch = undefined;
    }
  }

  function savepoint(sql, op, name) {
    state.db.exec(sql);
    if (op === 'SAVEPOINT') {
      savepoints.push({ name, position: batch.length, mark: state.hydrated.length });
    } else {
      const index = savepoints.findLastIndex(mark => mark.name === name);
      if (op === 'ROLLBACK TO') {
        batch.length = savepoints[index].position;
        undoImports(state, savepoints[index].mark);
      }
      savepoints.length = index + (op === 'ROLLBACK TO' ? 1 : 0);
    }
    return empty;
  }

  async function execute(sql, args) {
    const { db, capi } = state;
    const point = /^(SAVEPOINT|RELEASE|ROLLBACK TO)(?: SAVEPOINT)? (\w+);?$/i.exec(sql.trim());
    if (point) return savepoint(sql, point[1].toUpperCase(), point[2].toLowerCase());
    // Before the first pending write, indexed reads on deferred items can
    // use D1 directly. Recheck the revision before returning the rows.
    if (!batch.length && state.unloaded.has('items') &&
        /^\s*SELECT\s+(?:frac_index|MAX\(workspace_item_number\))\s+FROM\s+items\s+WHERE\b/i.test(sql) &&
        !/\b(?:changes|last_insert_rowid|total_changes)\s*\(/i.test(sql)) {
      const rows = await query(sql, args, { columnNames: true });
      if (await d1.prepare(revisionSQL).first('revision') !== state.revision) {
        throw new Error('D1 changed during transaction read');
      }
      return { rows, meta: empty.meta };
    }
    const stmt = await preparePreview(d1, state, sql, args);
    try {
      if (args.length) stmt.bind(args);
      const rows = stmt.columnCount ? [stmt.getColumnNames([])] : [];
      if (stmt.columnCount) rows.columnTypes = columnTypes(capi, stmt);
      const readOnly = capi.sqlite3_stmt_readonly(stmt.pointer);
      const write = readOnly ? null : bind(d1, sql, args);
      if (readOnly) {
        while (stmt.step()) rows.push(stmt.get([]));
        return { rows, meta: empty.meta };
      }
      // Consecutive inserts into different tables can produce the same ID.
      // Detect an insert even then. Restore the old counter for updates,
      // ignored inserts and upserts that took the update branch.
      const previousID = capi.sqlite3_last_insert_rowid(db.pointer);
      capi.sqlite3_set_last_insert_rowid(db.pointer, noInsert);
      let id;
      try {
        while (stmt.step()) rows.push(stmt.get([]));
      } finally {
        id = capi.sqlite3_last_insert_rowid(db.pointer);
        if (id === noInsert) capi.sqlite3_set_last_insert_rowid(db.pointer, previousID);
      }
      if (schemaDDL.test(sql)) {
        batch.push(write);
        return empty;
      }

      const changes = db.changes();
      const last = Number(id === noInsert ? previousID : id);
      if (!Number.isSafeInteger(last)) throw new RangeError('Row ID exceeds D1 precision');
      batch.push(write);
      // Guard both affected rows and generated identities inside the D1
      // transaction. A false result attempts to insert an invalid guard row.
      const check = 'INSERT INTO windshift_d1 SELECT 2,0 WHERE changes() <> ?';
      batch.push(id === noInsert
        ? d1.prepare(check).bind(changes)
        : d1.prepare(check + ' OR last_insert_rowid() <> ?').bind(changes, last));
      return { rows, meta: { changes, last_row_id: last } };
    } finally {
      stmt.finalize();
    }
  }

  async function run(sql, args) {
    switch (sql) {
      case 'BEGIN': await begin(); return empty;
      case 'COMMIT': await commit(); return empty;
      case 'ROLLBACK': rollback(); return empty;
    }
    const implicit = !batch;
    if (implicit && state?.revision == null && !schemaDDL.test(sql)) {
      const result = await single(sql, args);
      if (result) return result;
    }
    if (implicit) await begin();
    try {
      const result = await execute(sql, args);
      if (implicit) await commit();
      return result;
    } catch (error) {
      if (implicit && batch) rollback();
      throw error;
    }
  }

  // This is the prepared-statement surface consumed by workers-go's D1 driver.
  const WRITER = {
    prepare(sql) {
      return {
        bind(...args) {
          return {
            run: () => run(sql, args),
            raw: async () => (await run(sql, args)).rows,
          };
        },
      };
    },
  };
  const DB = {
    prepare(sql) {
      return {
        bind(...args) {
          return { raw: options => query(sql, args, options) };
        },
      };
    },
  };
  return { DB, WRITER };
}
