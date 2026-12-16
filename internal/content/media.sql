-- Media metadata is additive. Creating it when missing keeps schema v5
-- readable by executables that do not know about media records.
CREATE TABLE IF NOT EXISTS media (
    id TEXT PRIMARY KEY NOT NULL CHECK (length(id) = 32),
    mime_type TEXT NOT NULL,
    storage_key TEXT NOT NULL UNIQUE,
    alt_text TEXT NOT NULL,
    created_at INTEGER NOT NULL
);
