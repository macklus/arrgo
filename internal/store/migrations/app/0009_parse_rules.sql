-- Name parser rules (regular expressions). Builtin rules are synced from the code on
-- start; admins can disable them and add their own.
CREATE TABLE parse_rules (
  id         INTEGER PRIMARY KEY,
  kind       TEXT NOT NULL,             -- clean | tv | movie
  name       TEXT NOT NULL UNIQUE,
  pattern    TEXT NOT NULL,
  priority   INTEGER NOT NULL DEFAULT 100,
  enabled    INTEGER NOT NULL DEFAULT 1,
  builtin    INTEGER NOT NULL DEFAULT 0,
  example    TEXT NOT NULL DEFAULT '',
  updated_at INTEGER NOT NULL DEFAULT (unixepoch())
);
