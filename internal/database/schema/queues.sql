-- Support queues (WI-1603): user-defined work-item filters scoped to a
-- collection or the workspace default view (collection_id NULL). Built-in
-- presets are virtual and never seeded; a row with builtin_key set and
-- is_hidden = true dismisses that preset for the scope. A collection scope is
-- identified by collection_id alone; workspace_id is NULL for a collection
-- that spans multiple workspaces. group_id places a queue, or a built-in
-- override row, in a queue_groups section; position orders it inside that
-- section. description is shown under the queue name.

CREATE TABLE IF NOT EXISTS queues (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    workspace_id INTEGER,
    collection_id INTEGER,
    name TEXT NOT NULL,
    ql_query TEXT NOT NULL,
    filter_state TEXT,
    position INTEGER NOT NULL DEFAULT 0,
    created_by INTEGER,
    builtin_key TEXT,
    is_hidden BOOLEAN NOT NULL DEFAULT false,
    group_id INTEGER,
    description TEXT,
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (workspace_id) REFERENCES workspaces(id) ON DELETE CASCADE,
    FOREIGN KEY (collection_id) REFERENCES collections(id) ON DELETE CASCADE,
    FOREIGN KEY (created_by) REFERENCES users(id) ON DELETE SET NULL,
    FOREIGN KEY (group_id) REFERENCES queue_groups(id) ON DELETE SET NULL
);

CREATE INDEX IF NOT EXISTS idx_queues_workspace_scope ON queues(workspace_id, collection_id, position);
CREATE INDEX IF NOT EXISTS idx_queues_collection_scope ON queues(collection_id, position);
CREATE INDEX IF NOT EXISTS idx_queues_group ON queues(group_id, position);
CREATE UNIQUE INDEX IF NOT EXISTS uq_queues_ws_builtin ON queues(workspace_id, builtin_key) WHERE collection_id IS NULL AND builtin_key IS NOT NULL;
CREATE UNIQUE INDEX IF NOT EXISTS uq_queues_coll_builtin ON queues(collection_id, builtin_key) WHERE collection_id IS NOT NULL AND builtin_key IS NOT NULL;
