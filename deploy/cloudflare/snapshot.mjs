import { itemSelection, supportsItemKeys } from './item-rows.mjs';

function identifier(name) {
  return '"' + name.replaceAll('"', '""') + '"';
}

function copyRows(db, table, rows) {
  if (!rows.length) return;
  const columns = Object.keys(rows[0]);
  // An import of the remaining items must preserve any existing previews.
  const insert = db.prepare('INSERT INTO ' + identifier(table)
    + ' (' + columns.map(identifier).join(',') + ') VALUES (' + columns.map(() => '?').join(',') + ')'
    + (table === 'items' ? ' ON CONFLICT(id) DO NOTHING' : ''));
  try {
    for (const row of rows) {
      insert.bind(columns.map(key => Array.isArray(row[key]) ? new Uint8Array(row[key]) : row[key]));
      insert.stepReset();
    }
  } finally {
    insert.finalize();
  }
}

export const revisionSQL = 'SELECT revision FROM windshift_d1 WHERE id = 1';

// Ordinary reads need only the declarations for SQLite type and read-only
// checks. A service that never writes need not fetch the installation data.
export async function declarations(d1, lib) {
  const { results: schema } = await d1.prepare(`
    SELECT type, name, sql FROM sqlite_schema
    WHERE sql IS NOT NULL AND name NOT GLOB 'sqlite_*' AND name NOT GLOB '_cf_*'
      AND name NOT IN ('d1_migrations', 'windshift_d1', 'windshift_webhooks')
      AND NOT (type = 'table' AND name GLOB 'items_fts_*')
    ORDER BY rowid`).all();
  const db = new lib.oo1.DB(':memory:', 'c');
  try {
    const tables = [];
    for (const { type, name, sql } of schema) {
      if (type !== 'table' && type !== 'view') continue;
      db.exec(sql);
      if (type === 'table' && !/^CREATE VIRTUAL TABLE/i.test(sql)) tables.push(name);
    }
    // Preparing an UPSERT resolves its conflict target against unique indexes.
    const deferred = [];
    for (const { type, sql } of schema) {
      if (type === 'index' && /^CREATE UNIQUE INDEX/i.test(sql)) db.exec(sql);
      else if (type === 'index' || type === 'trigger') deferred.push({ sql });
    }
    return { db, capi: lib.capi, tables, deferred, revision: null };
  } catch (error) {
    db.close();
    throw error;
  }
}

const pageSize = 512;

// Group the tables into empty, small and deferred with a bounded probe.
// This avoids transferring rows for unused features and large archives.
async function populatedTables(d1, tables, unloaded) {
  const checks = [];
  const width = 64; // D1 allows 100 columns per result
  for (let i = 0; i < tables.length; i += width) {
    const group = tables.slice(i, i + width);
    const columns = group.map((name, n) =>
      'CASE WHEN EXISTS(SELECT 1 FROM ' + identifier(name) + ' LIMIT 1 OFFSET ' + (pageSize - 1) + ') THEN 2 '
      + 'ELSE EXISTS(SELECT 1 FROM ' + identifier(name) + ') END AS t' + n);
    checks.push(d1.prepare('SELECT ' + columns.join(',')));
  }
  const results = await d1.batch(checks);
  return tables.filter((name, i) => {
    const kind = results[Math.floor(i / width)].results[0]['t' + (i % width)];
    if (kind === 2) {
      unloaded.add(name);
      return false;
    }
    return kind !== 0;
  });
}

// Bound the number of rows held in JS while populating the scratch database.
// All ordinary tables in this checkpoint have a rowid. Copy it explicitly
// so tables with text or composite keys retain gaps after rows are deleted.
// Otherwise the next insert can disagree with D1 after a cold start.
async function copyTables(d1, db, tables, bounds) {
  const order = ' ORDER BY _rowid_ LIMIT ' + pageSize;
  let pages = tables.map(table => ({
    table, bound: bounds?.get(table), select: 'SELECT _rowid_ AS _rowid_, * FROM ' + identifier(table),
  }));
  while (pages.length) {
    const batch = await d1.batch(pages.map(({ select, after, bound }) => {
      const conditions = [], args = [];
      if (after !== undefined) { conditions.push('_rowid_ > ?'); args.push(after); }
      if (bound !== undefined) { conditions.push('_rowid_ <= ?'); args.push(bound); }
      const where = conditions.length ? ' WHERE ' + conditions.join(' AND ') : '';
      return d1.prepare(select + where + order).bind(...args);
    }));
    const next = [];
    for (const [i, { results }] of batch.entries()) {
      const page = pages[i];
      copyRows(db, page.table, results);
      if (results.length === pageSize) {
        const after = results.at(-1)._rowid_;
        if (!Number.isSafeInteger(after)) throw new RangeError('Row ID exceeds D1 precision');
        next.push({ ...page, after });
      }
    }
    pages = next;
  }
}

// Only interactive transactions and long-pattern fallbacks need rows, sequences,
// indexes and triggers. Reuse the declarations and verify a consistent revision.
export async function populate(d1, state) {
  const { db, deferred } = state;
  try {
    const revision = await d1.prepare(revisionSQL).first('revision');
    if (!Number.isSafeInteger(revision) || revision < 0) throw new Error('Missing or invalid D1 revision');
    state.hydrated = [];
    state.unloaded = new Set();
    const tables = await populatedTables(d1, state.tables, state.unloaded);
    db.exec('PRAGMA foreign_keys=OFF; BEGIN');
    for (let i = 0; i < tables.length; i += 32) {
      await copyTables(d1, db, tables.slice(i, i + 32));
    }
    const { results: sequence } = await d1.prepare('SELECT name, seq FROM sqlite_sequence').all();
    db.exec('DELETE FROM sqlite_sequence');
    copyRows(db, 'sqlite_sequence', sequence);
    db.exec("INSERT INTO items_fts(items_fts) VALUES('rebuild')");
    for (const { sql } of deferred) db.exec(sql);
    db.exec('COMMIT; PRAGMA foreign_keys=ON');
    if (revision !== await d1.prepare(revisionSQL).first('revision')) {
      throw new Error('D1 changed while loading transaction snapshot');
    }
    state.bounds = new Map(sequence.filter(({ name, seq }) =>
      appendTables.has(name) && Number.isSafeInteger(seq) && seq > 0).map(({ name, seq }) => [name, seq]));
    state.itemKeys = state.unloaded.has('items') && sequence.some(({ name, seq }) =>
      name === 'items' && Number.isSafeInteger(seq) && seq > 0) && supportsItemKeys(db);
    state.revision = revision;
    if (state.unloaded.size) watchTables(state);
    state.deferred = state.tables = undefined;
    return state;
  } catch (error) {
    db.close();
    throw error;
  }
}

// These tables have an AUTOINCREMENT key and no other unique constraint.
// A simple append with an implicit ID only needs sqlite_sequence. On first
// use of the older rows, load through the original high water mark so we
// retain any newer rows that were already previewed or committed.
const appendTables = new Set(['audit_logs', 'comments', 'item_change_log', 'item_history', 'webhook_deliveries']);
const valuesInsert = /^\s*INSERT\s+INTO\s+(\w+)\s*\(([\w,\s]+)\)\s*VALUES\s*\(/i;

// Examine each statement using SQLite's own parser so that views, joins,
// triggers and cascades contribute dependencies as well as the SQL text.
// An authorizer must not change its connection. Fetch rows after prepare.
function watchTables(state) {
  const itemTriggers = new Set(['trg_items_change_insert', 'trg_items_change_update', 'items_fts_ai', 'items_fts_au']);
  const { db, capi } = state;
  // Only an INSERT with an implicit, newly allocated ID can skip SQLite's
  // checks for existing children of that new user or workspace.
  const childKeys = new Set();
  for (const child of state.unloaded) {
    for (const ref of db.selectValues(`SELECT "table" || '.' || "from" FROM pragma_foreign_key_list(?)
        WHERE "table" IN ('users', 'workspaces') AND "to" = 'id'`, [child])) {
      childKeys.add(child + '.' + ref);
    }
  }
  const rc = capi.sqlite3_set_authorizer(db.pointer, (_, action, name, column, schema, source) => {
    const plan = state.plan;
    if (!plan) return capi.SQLITE_OK;
    if (name === 'items' && source && !itemTriggers.has(source)) {
      plan.external = true;
    }
    switch (action) {
      case capi.SQLITE_SELECT:
        // The user validation triggers use SELECT RAISE. A trigger's
        // actual reads always go through plan.tables below.
        if (!source || plan.insert !== 'users') plan.simple = false;
        break;
      case capi.SQLITE_INSERT:
        if (state.bounds.has(name) && (name === plan.insert ||
            (name === 'item_change_log' && source && source.startsWith('trg_items_change_')))) break;
        plan.tables.add(name);
        break;
      case capi.SQLITE_READ: {
        // RETURNING id and probes for already-satisfied child references
        // need no previous rows on a plain insert. Subqueries still do.
        const returning = plan.insert === name && column === 'id';
        const child = plan.insert === 'items' && column === 'item_id' &&
          (name === 'comments' || name === 'item_history');
        const owner = plan.insert && childKeys.has(name + '.' + plan.insert + '.' + column);
        if (!source && ((state.bounds.has(name) && (returning || child)) || owner)) plan.probes.add(name);
        else plan.tables.add(name);
        break;
      }
      case capi.SQLITE_UPDATE:
      case capi.SQLITE_DELETE:
        plan.simple = false;
        plan.tables.add(name);
        break;
      case capi.SQLITE_CREATE_INDEX:
      case capi.SQLITE_CREATE_TRIGGER:
      case capi.SQLITE_ALTER_TABLE:
        plan.tables.add(column);
        break;
      case capi.SQLITE_PRAGMA:
        for (const table of state.unloaded) plan.tables.add(table);
        break;
    }
    return capi.SQLITE_OK;
  }, 0);
  if (rc) throw new Error('Cannot track SQLite table access');
}

function constraints(state, enabled) {
  const { db, capi } = state;
  for (const option of [capi.SQLITE_DBCONFIG_ENABLE_FKEY, capi.SQLITE_DBCONFIG_ENABLE_TRIGGER]) {
    if (capi.sqlite3_db_config(db.pointer, option, enabled, 0)) throw new Error('Cannot set SQLite import mode');
  }
}

export async function preparePreview(d1, state, sql, args) {
  const { db, capi, unloaded } = state;
  if (!unloaded.size) return db.prepare(sql);
  const match = valuesInsert.exec(sql);
  const insert = match && !/\b(?:id|rowid|_rowid_|oid)\b/i.test(match[2]) ? match[1].toLowerCase() : null;
  const plan = { insert, simple: !!insert, tables: new Set(), probes: new Set() };
  let stmt;
  state.plan = plan;
  try {
    stmt = db.prepare(sql);
  } finally {
    state.plan = undefined;
  }
  if (!plan.simple) for (const name of plan.probes) plan.tables.add(name);
  if (plan.tables.has('items_fts')) plan.tables.add('items');
  let partial;
  if (args && !plan.external && state.itemKeys && unloaded.has('items') && plan.tables.has('items')) {
    partial = itemSelection(db, sql, args);
    if (partial) plan.tables.delete('items');
  }
  const needed = [...plan.tables].filter(name => unloaded.has(name));
  if (!needed.length && !partial?.where && (partial?.workspace === undefined ||
      db.selectValue('SELECT workspace_id FROM items WHERE id=?', [partial.id]) === partial.workspace)) return stmt;
  stmt.finalize();

  const previousID = capi.sqlite3_last_insert_rowid(db.pointer);
  db.exec('SAVEPOINT load_tables');
  try {
    // Importing committed rows must not repeat triggers or require parent
    // rows from a table whose contents may have been deferred too.
    try {
      constraints(state, 0);
      if (partial?.where) {
        const { results } = await d1.prepare('SELECT * FROM items WHERE ' + partial.where).bind(...partial.params).all();
        const added = results.filter(row => !db.selectValue('SELECT 1 FROM items WHERE id=?', [row.id]));
        copyRows(db, 'items', added);
        if (added.length) db.exec({
          sql: 'INSERT INTO items_fts(rowid,title,description) SELECT id,title,description FROM items WHERE id IN (SELECT value FROM json_each(?))',
          bind: [JSON.stringify(added.map(row => row.id))],
        });
      }
      if (partial?.workspace !== undefined &&
          db.selectValue('SELECT workspace_id FROM items WHERE id=?', [partial.id]) !== partial.workspace) {
        needed.push('items'); // a move can conflict with a number in another workspace
      }
      await copyTables(d1, db, needed, state.bounds);
      if (needed.includes('items')) db.exec("INSERT INTO items_fts(items_fts) VALUES('rebuild')");
    } finally {
      capi.sqlite3_set_last_insert_rowid(db.pointer, previousID);
      constraints(state, 1);
    }
    if (await d1.prepare(revisionSQL).first('revision') !== state.revision) {
      throw new Error('D1 changed while loading transaction tables');
    }
    db.exec('RELEASE load_tables');
  } catch (error) {
    db.exec('ROLLBACK TO load_tables; RELEASE load_tables');
    throw error;
  }
  for (const name of needed) {
    unloaded.delete(name);
    state.hydrated.push(name);
  }
  return db.prepare(sql);
}

// Imported rows participate in the SQLite transaction and its savepoints.
export function undoImports(state, mark) {
  for (const table of state.hydrated.splice(mark)) state.unloaded.add(table);
}
