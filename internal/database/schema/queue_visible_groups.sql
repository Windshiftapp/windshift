-- Per-queue visibility: a queue with rows here is listed only to members of
-- at least one of the user groups, plus whoever manages the queues of its
-- scope. No rows means the queue is visible to everyone who can read the
-- scope. The restriction hides the queue, not the work items it matches.
-- A built-in preset is restricted through its override row in queues.

CREATE TABLE IF NOT EXISTS queue_visible_groups (
    queue_id INTEGER NOT NULL,
    group_id INTEGER NOT NULL,
    PRIMARY KEY (queue_id, group_id),
    FOREIGN KEY (queue_id) REFERENCES queues(id) ON DELETE CASCADE,
    FOREIGN KEY (group_id) REFERENCES groups(id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_queue_visible_groups_group ON queue_visible_groups(group_id);
