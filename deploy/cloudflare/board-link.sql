-- The first read-only demo did not tell visitors how to open the workspace.
-- Limit this change to its original description on an unclaimed installation.
UPDATE collections
SET description = 'Read-only public view. Sign in at /workspaces/' || workspace_id || '/board to edit.'
WHERE public_slug = 'cloudflare' AND is_public AND board_enabled
  AND name = 'Windshift on Workers' AND description = 'Local D1 migration plan'
  AND ql_query = 'workspaceKey = "CF"'
  AND workspace_id IN (SELECT id FROM workspaces WHERE key = 'CF')
  AND NOT EXISTS (SELECT 1 FROM users);
