-- Preserve initialized installations. Older board-only builds set the flag
-- without creating an administrator or any users.
UPDATE system_settings SET value = 'false'
WHERE key = 'setup_completed' AND NOT EXISTS (SELECT 1 FROM users)
  AND EXISTS (SELECT 1 FROM collections WHERE public_slug = 'cloudflare');

-- A failed comparison must abort the entire batch, including prior statements.
CREATE TABLE windshift_d1 (
    id INTEGER PRIMARY KEY CHECK(id = 1),
    revision INTEGER NOT NULL CHECK(revision >= 0)
);
INSERT INTO windshift_d1 VALUES (1, 0);
