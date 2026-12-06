-- Iteration 11: import lists and the exclusion list.
CREATE TABLE import_lists (
  id          INTEGER PRIMARY KEY,
  name        TEXT NOT NULL UNIQUE,
  type        TEXT NOT NULL,            -- tmdb_list | tmdb_popular | ids
  config_json TEXT NOT NULL DEFAULT '{}',
  interval_s  INTEGER NOT NULL DEFAULT 86400,
  enabled     INTEGER NOT NULL DEFAULT 1
);

CREATE TABLE exclusions (
  id         INTEGER PRIMARY KEY,
  kind       TEXT NOT NULL,
  key        TEXT NOT NULL,             -- provider:id, e.g. tmdb:438631
  title      TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL DEFAULT (unixepoch()),
  UNIQUE(kind, key)
);
