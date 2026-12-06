-- Metanode bookkeeping: rows seen by the last full import (to detect removals), removals
-- published in delta packs, cross-provider ids (imdb ↔ tmdb ...) and scratch space for
-- dump imports.
ALTER TABLE entities ADD COLUMN seen_at INTEGER NOT NULL DEFAULT 0;

CREATE TABLE tombstones (
  kind       TEXT NOT NULL,
  id         TEXT NOT NULL,
  deleted_at INTEGER NOT NULL,
  PRIMARY KEY (kind, id)
);
CREATE INDEX tombstones_deleted ON tombstones(deleted_at);

CREATE TABLE entity_ids (
  kind     TEXT NOT NULL,
  provider TEXT NOT NULL,              -- imdb, tmdb, tvdb, mbid, olid, isbn...
  pid      TEXT NOT NULL,
  id       TEXT NOT NULL,              -- entities.id
  PRIMARY KEY (kind, provider, pid, id)
);
CREATE INDEX entity_ids_entity ON entity_ids(kind, id);
CREATE INDEX entity_ids_pid ON entity_ids(kind, pid);

CREATE TABLE scratch (
  key   TEXT PRIMARY KEY,
  value TEXT NOT NULL
) WITHOUT ROWID;
