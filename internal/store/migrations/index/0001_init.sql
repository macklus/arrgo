-- index.db: items de todas las fuentes. Regenerable.

CREATE TABLE items (
  id           INTEGER PRIMARY KEY,
  source_id    INTEGER NOT NULL,
  guid         TEXT NOT NULL,
  title        TEXT NOT NULL,
  title_norm   TEXT NOT NULL,
  size         INTEGER,
  published_at INTEGER,
  source_ref   TEXT NOT NULL,       -- magnet / nzb url / tg://chat/msg / http
  kind         TEXT,
  year         INTEGER,
  season       INTEGER,
  episode      INTEGER,
  quality      TEXT,
  codec        TEXT,
  lang         TEXT,
  grp          TEXT,
  parsed_ver   INTEGER NOT NULL DEFAULT 0,
  UNIQUE(source_id, guid)
);
CREATE INDEX items_lookup ON items(kind, title_norm, season, episode);
CREATE INDEX items_pub ON items(published_at);

CREATE VIRTUAL TABLE items_fts USING fts5(title_norm, content='items', content_rowid='id');
CREATE TRIGGER items_ai AFTER INSERT ON items BEGIN
  INSERT INTO items_fts(rowid, title_norm) VALUES (new.id, new.title_norm);
END;
CREATE TRIGGER items_ad AFTER DELETE ON items BEGIN
  INSERT INTO items_fts(items_fts, rowid, title_norm) VALUES ('delete', old.id, old.title_norm);
END;
CREATE TRIGGER items_au AFTER UPDATE OF title_norm ON items BEGIN
  INSERT INTO items_fts(items_fts, rowid, title_norm) VALUES ('delete', old.id, old.title_norm);
  INSERT INTO items_fts(rowid, title_norm) VALUES (new.id, new.title_norm);
END;

CREATE TABLE source_cursors (
  source_id    INTEGER PRIMARY KEY,
  cursor       TEXT,
  last_poll_at INTEGER
);
