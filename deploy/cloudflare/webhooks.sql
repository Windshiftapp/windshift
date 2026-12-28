-- Private to the binding. Independent of the application's transaction preview.
CREATE TABLE windshift_webhooks (
    id TEXT PRIMARY KEY,
    payload TEXT NOT NULL,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);
