-- A local, anonymous board for exploring this port with the stock Windshift UI.
INSERT INTO workspaces (name, key, description)
VALUES ('Cloudflare', 'CF', 'Windshift on Workers and D1');

INSERT INTO collections
    (name, search_name, description, ql_query, workspace_id, is_public, public_slug,
     board_enabled, board_ever_published)
SELECT 'Windshift on Workers', 'windshift on workers',
       'Read-only public view. Sign in at /workspaces/' || id || '/board to edit.',
       'workspaceKey = "CF"', id, TRUE, 'cloudflare', TRUE, TRUE
FROM workspaces WHERE key = 'CF';

WITH roadmap(n, title, body, status, priority, rank) AS (
    VALUES
    (1, 'Migrate the SQLite schema', 'Reuse the **Windshift initializer** and validate foreign keys, triggers and FTS5 on local D1.', 'done', 'high', '0|a0'),
    (2, 'Run the public board on Workers', 'Compile the Go handlers to WebAssembly and serve the existing Svelte build through Workers Static Assets.', 'in_progress', 'high', '0|a1'),
    (3, 'Port transactional writes', 'Use atomic D1 batches for related writes and guard concurrent updates.', 'open', 'critical', '0|a2'),
    (4, 'Validate session and permission handling', 'Verify session expiry, CSRF checks and access revocation across requests before exposing private workspaces.', 'open', 'high', '0|a3'),
    (5, 'Move attachment bodies out of SQL', 'Stream files through an object store. Keep metadata and access checks in Windshift.', 'open', 'medium', '0|a4')
)
INSERT INTO items (workspace_id, workspace_item_number, title, description, status_id,
                   priority_id, item_type_id, frac_index, last_active_at)
SELECT w.id, r.n, r.title, r.body, s.id, p.id, it.id, r.rank, CURRENT_TIMESTAMP
FROM roadmap r
JOIN workspaces w ON w.key = 'CF'
JOIN statuses s ON s.builtin_key = r.status
JOIN priorities p ON p.builtin_key = r.priority
JOIN item_types it ON it.builtin_key = 'task';
