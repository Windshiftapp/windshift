-- Support queue groups: one level of named, ordered sections for the queue
-- panel. A group shares the scope rules of queues: a collection or, when
-- collection_id is NULL, the workspace default view. Deleting a group keeps
-- its queues and moves them back to the ungrouped section.

CREATE TABLE IF NOT EXISTS queue_groups (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    workspace_id INTEGER,
    collection_id INTEGER,
    name TEXT NOT NULL,
    description TEXT,
    color TEXT,
    position INTEGER NOT NULL DEFAULT 0,
    created_by INTEGER,
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (workspace_id) REFERENCES workspaces(id) ON DELETE CASCADE,
    FOREIGN KEY (collection_id) REFERENCES collections(id) ON DELETE CASCADE,
    FOREIGN KEY (created_by) REFERENCES users(id) ON DELETE SET NULL
);

CREATE INDEX IF NOT EXISTS idx_queue_groups_workspace_scope ON queue_groups(workspace_id, collection_id, position);
CREATE INDEX IF NOT EXISTS idx_queue_groups_collection_scope ON queue_groups(collection_id, position);
