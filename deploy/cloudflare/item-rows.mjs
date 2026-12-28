// Item preimages for the SQLite transaction preview. Keep the item table
// deferred for common point operations. A change to a unique key must load
// all possible collisions. Deletes and unknown ranges need the whole table.
// No SQL is rewritten. Both SQLite engines still run the original statement.
const columns = String.raw`\w+(?: *, *\w+)*`;
const idSelect = new RegExp('^select ' + columns + ' from items where id *= *\\?$');
const projection = new RegExp(' (?:from|join) \\(select ' + columns + ' from items where id *= *\\?\\) ');
const insert = /^insert into (\w+) *\(([\w, ]+)\) values *(\([?, ]+\)(?: *, *\([?, ]+\))*)(?: returning id)?$/;
const update = /^update items set (\w+ *= *\?(?: *, *\w+ *= *\?)*) where id *= *\?$/;
const identity = new Set(['id', 'rowid', 'oid', '_rowid_']);
const unique = new Set(['workspace_item_number', 'frac_index', 'incident_id']);
const references = ['parent_id', 'related_work_item_id', 'merged_into_item_id'];

// Disable point loading if the schema gains more keys to check.
export function supportsItemKeys(db) {
  const indexes = db.selectValues(`SELECT group_concat(CASE WHEN k.coll = 'BINARY' AND k.cid >= 0 THEN k.name ELSE '!' END ORDER BY k.seqno)
    FROM pragma_index_list('items') AS i, pragma_index_xinfo(i.name) AS k
    WHERE i."unique" AND k."key"
    GROUP BY i.name`);
  const foreign = db.selectValues(`SELECT CASE WHEN "to" = 'id' THEN "from" ELSE '!' END
    FROM pragma_foreign_key_list('items') WHERE "table" = 'items' COLLATE NOCASE`);
  return indexes.length === 3 && ['frac_index', 'workspace_id,workspace_item_number', 'incident_id']
    .every(key => indexes.includes(key)) && foreign.every(name => references.includes(name));
}

function insertKeys(match, args) {
  const [, table, names, values] = match;
  const fields = names.split(',').map(name => name.trim());
  const rows = values.slice(1, -1).split(/\) *, *\(/);
  if (new Set(fields).size !== fields.length || args.length !== fields.length * rows.length ||
      rows.some(row => row.split(',').length !== fields.length || !/^ *\?(?: *, *\?)* *$/.test(row))) return;
  if (table === 'items') {
    if (rows.length !== 1 || fields.some(name => identity.has(name))) return;
    const data = Object.fromEntries(fields.map((name, i) => [name, args[i]]));
    if (!Number.isSafeInteger(data.workspace_id) || !Number.isSafeInteger(data.workspace_item_number) ||
        typeof data.frac_index !== 'string') return;
    // Include collisions so that Windshift can handle a duplicate during
    // the statement, before attempting to commit the batch.
    return {
      ids: references.map(name => data[name]),
      conflicts: [data.workspace_id, data.workspace_item_number, data.frac_index, data.incident_id ?? null],
    };
  }
  if (table !== 'item_history' && table !== 'comments') return;
  const key = fields.indexOf('item_id');
  if (key >= 0) return { ids: rows.map((_, i) => args[i * fields.length + key]) };
}

function keysFor(query, args) {
  if (idSelect.test(query)) return { ids: [args[0]] };
  const added = insert.exec(query);
  if (added) return insertKeys(added, args);

  // lockRankBlock checks workspace and iteration membership for every
  // moved item and both neighbors. updateFracIndexes generates exactly
  // three bindings per row, repeating the ID in the final IN list.
  if (/^select id, workspace_id, iteration_id from items where id in \(\?(?:, ?\?)*\) order by id$/.test(query)) {
    return { ids: args };
  }
  if (query.startsWith('update items set frac_index = case id')) {
    const count = args.length / 3;
    if (!Number.isInteger(count) || !count || query !== 'update items set frac_index = case id'
        + ' when ? then ?'.repeat(count) + ' else frac_index end where id in (?' + ',?'.repeat(count - 1) + ')') return;
    const ids = args.slice(-count);
    const ranks = [];
    for (const [i, id] of ids.entries()) {
      const rank = args[2 * i + 1];
      if (!Number.isSafeInteger(id) || args[2 * i] !== id || typeof rank !== 'string') return;
      ranks.push(rank);
    }
    return { ids, ranks };
  }

  const changed = update.exec(query);
  if (changed) {
    const fields = changed[1].split(',').map(pair => pair.split('=')[0].trim());
    if (new Set(fields).size !== fields.length || fields.some(name => identity.has(name) || unique.has(name))) return;
    const data = Object.fromEntries(fields.map((name, i) => [name, args[i]]));
    const id = args.at(-1);
    return { ids: [id, ...references.map(name => data[name])], id, workspace: data.workspace_id };
  }

  // These child mutations access items only for their item_id foreign key.
  if (query === 'delete from action_trigger_marks where item_id = ?') return { ids: [args[0]] };
  // The optional webhook delivery link may disappear before dispatch finishes.
  if (query === 'insert into webhook_deliveries (channel_id, item_id, event_type, attempt_type, transport, '
      + 'request_url, requested_at, response_status_code, response_time_ms, success, error_message, response_preview) '
      + 'values (?, (select id from items where id = ?), ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)') return { ids: [args[1]] };
  if (query === 'insert into item_watches (user_id, item_id, is_active, watch_reason, created_at, updated_at) '
      + 'values (?, ?, ?, ?, current_timestamp, current_timestamp) on conflict (user_id, item_id) do update set '
      + 'is_active = ?, watch_reason = ?, updated_at = current_timestamp') return { ids: [args[1]] };

  // Support events and source-control delivery join one item by ID. Accept
  // only a single unquoted and parameterized subquery as the item source.
  if (query.startsWith('select ') || query.startsWith('insert into item_support_events ')) {
    const one = projection.exec(query);
    if (one && !/\?\d|\bitems_fts\b/.test(query) && !/[^\w ,.?=()]/.test(query) && query.match(/\bitems\b/g).length === 1) {
      const position = query.slice(0, one.index).split('?').length - 1;
      return { ids: [args[position]] };
    }
  }
}

export function itemSelection(db, sql, args) {
  const query = sql.trim().toLowerCase().replace(/\s+/g, ' ').replace(/;$/, '');
  if ((query.match(/\?/g)?.length ?? 0) !== args.length) return;
  const plan = keysFor(query, args);
  if (!plan) return;
  const ids = [];
  for (const id of new Set(plan.ids)) {
    if (id == null) continue;
    if (!Number.isSafeInteger(id)) return;
    if (!db.selectValue('SELECT 1 FROM items WHERE id=?', [id])) ids.push(id);
  }
  const where = [], params = [];
  if (ids.length) {
    where.push('id IN (SELECT value FROM json_each(?))');
    params.push(JSON.stringify(ids));
  }
  if (plan.conflicts) {
    where.push('(workspace_id = ? AND workspace_item_number = ?)', 'frac_index = ?', '(incident_id IS NOT NULL AND incident_id = ?)');
    params.push(...plan.conflicts);
  }
  if (plan.ranks) {
    // Rank uniqueness spans workspaces. Fetch conflicts even when every
    // moved item is already present in the preview.
    where.push('frac_index IN (SELECT value FROM json_each(?))');
    params.push(JSON.stringify(plan.ranks));
  }
  return { where: where.join(' OR '), params, id: plan.id, workspace: plan.workspace };
}
