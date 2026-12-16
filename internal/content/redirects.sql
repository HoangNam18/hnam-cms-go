-- Redirects are additive. Creating them when missing keeps schema v5
-- readable by executables that do not serve redirects.
CREATE TABLE IF NOT EXISTS article_redirects (
    old_slug TEXT PRIMARY KEY NOT NULL,
    new_slug TEXT NOT NULL CHECK (new_slug <> old_slug),
    created_at INTEGER NOT NULL
);
