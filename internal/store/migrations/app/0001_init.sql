-- app.db: estado crítico. Backup diario.

CREATE TABLE quality_profiles (
  id        INTEGER PRIMARY KEY,
  name      TEXT NOT NULL UNIQUE,
  kind      TEXT NOT NULL,            -- movie | tv | music | book
  def_json  TEXT NOT NULL             -- quality.Profile serializado
);

CREATE TABLE root_folders (
  id         INTEGER PRIMARY KEY,
  kind       TEXT NOT NULL,
  path       TEXT NOT NULL UNIQUE,
  profile_id INTEGER REFERENCES quality_profiles(id)
);

CREATE TABLE sources (
  id          INTEGER PRIMARY KEY,
  name        TEXT NOT NULL UNIQUE,
  type        TEXT NOT NULL,          -- torznab | newznab | rss | telegram | scraper
  config_json TEXT NOT NULL,
  interval_s  INTEGER NOT NULL DEFAULT 900,
  enabled     INTEGER NOT NULL DEFAULT 1
);

CREATE TABLE entities (
  id           INTEGER PRIMARY KEY,
  kind         TEXT NOT NULL,
  parent_id    INTEGER REFERENCES entities(id),  -- episodio → serie, pista → álbum
  title        TEXT NOT NULL,
  year         INTEGER,
  season       INTEGER,
  episode      INTEGER,
  ids_json     TEXT NOT NULL DEFAULT '{}',       -- tmdb, imdb, tvdb, mbid, isbn
  images_json  TEXT NOT NULL DEFAULT '{}',       -- solo referencias
  monitored    INTEGER NOT NULL DEFAULT 1,
  profile_id   INTEGER REFERENCES quality_profiles(id),
  root_id      INTEGER REFERENCES root_folders(id),
  added_at     INTEGER NOT NULL DEFAULT (unixepoch())
);
CREATE INDEX entities_kind ON entities(kind, monitored);
CREATE INDEX entities_parent ON entities(parent_id);

CREATE TABLE library_files (
  id           INTEGER PRIMARY KEY,
  root_id      INTEGER NOT NULL REFERENCES root_folders(id),
  rel_path     TEXT NOT NULL,
  size         INTEGER NOT NULL,
  mtime        INTEGER NOT NULL,
  inode        INTEGER,
  phash        TEXT,                 -- hash parcial: primer y último MB
  entity_id    INTEGER REFERENCES entities(id),
  quality      TEXT,
  probe_json   TEXT,
  status       TEXT NOT NULL DEFAULT 'unmapped', -- matched | unmapped | missing
  last_seen_at INTEGER NOT NULL,
  UNIQUE(root_id, rel_path)
);
CREATE INDEX library_files_entity ON library_files(entity_id);

CREATE TABLE jobs (
  id          INTEGER PRIMARY KEY,
  entity_id   INTEGER NOT NULL REFERENCES entities(id),
  state       TEXT NOT NULL,
  release_json TEXT,
  client      TEXT,
  client_ref  TEXT,
  path        TEXT,
  error       TEXT,
  updated_at  INTEGER NOT NULL DEFAULT (unixepoch())
);
CREATE INDEX jobs_state ON jobs(state);

CREATE TABLE history (
  id         INTEGER PRIMARY KEY,
  entity_id  INTEGER REFERENCES entities(id),
  event      TEXT NOT NULL,          -- grabbed | imported | upgraded | failed | deleted
  data_json  TEXT,
  at         INTEGER NOT NULL DEFAULT (unixepoch())
);

CREATE TABLE blocklist (
  id         INTEGER PRIMARY KEY,
  source_id  INTEGER,
  guid       TEXT,
  title      TEXT NOT NULL,
  reason     TEXT,
  at         INTEGER NOT NULL DEFAULT (unixepoch()),
  UNIQUE(source_id, guid)
);

CREATE TABLE tags (id INTEGER PRIMARY KEY, name TEXT NOT NULL UNIQUE);
CREATE TABLE entity_tags (entity_id INTEGER REFERENCES entities(id), tag_id INTEGER REFERENCES tags(id), PRIMARY KEY(entity_id, tag_id));

CREATE TABLE publishers (           -- packs de índice y de metadata
  pubkey      TEXT PRIMARY KEY,
  name        TEXT NOT NULL,
  trust       TEXT NOT NULL DEFAULT 'ask'   -- ask | auto | blocked
);

-- Vista: lo que falta (monitorizado y sin fichero emparejado).
CREATE VIEW wanted_missing AS
SELECT e.* FROM entities e
WHERE e.monitored = 1
  AND NOT EXISTS (SELECT 1 FROM library_files f WHERE f.entity_id = e.id AND f.status = 'matched');
