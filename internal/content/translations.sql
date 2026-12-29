-- Translation links are additive. Creating them when missing keeps schema v6
-- readable by executables that do not know about translations. Each linked
-- article keeps its own revisions and publication state.
CREATE TABLE IF NOT EXISTS translation_groups (
    id INTEGER PRIMARY KEY AUTOINCREMENT
);

CREATE TABLE IF NOT EXISTS article_translations (
    article_id INTEGER PRIMARY KEY REFERENCES articles (id),
    group_id INTEGER NOT NULL REFERENCES translation_groups (id),
    language TEXT NOT NULL,
    UNIQUE (group_id, language)
);
