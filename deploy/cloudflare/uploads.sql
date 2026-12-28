-- Registered before R2 publication. A restart can claim unfinished
-- uploads before accepting requests. The guarded INSERT into attachments
-- then cannot link a file which recovery is reclaiming.
CREATE TABLE windshift_uploads (
    id TEXT PRIMARY KEY,
    file_path TEXT NOT NULL UNIQUE,
    thumbnail_path TEXT NOT NULL,
    claimed INTEGER NOT NULL DEFAULT 0 CHECK (claimed IN (0, 1))
);
CREATE INDEX windshift_attachment_files ON attachments(file_path);
CREATE INDEX windshift_attachment_thumbnails ON attachments(thumbnail_path);
