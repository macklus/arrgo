-- meta-<provider>.db: metadata imported from packs (or maintained by a metanode). Regenerable.
CREATE TABLE entities (
  kind        TEXT NOT NULL,             -- movie | tv | music | book
  id          TEXT NOT NULL,             -- provider id
  title       TEXT NOT NULL,
  search_norm TEXT NOT NULL,             -- normalised title and alternative titles
  year        INTEGER NOT NULL DEFAULT 0,
  popularity  REAL NOT NULL DEFAULT 0,
  data_json   TEXT NOT NULL,             -- core.Entity (with children for series)
  updated_at  INTEGER NOT NULL,
  PRIMARY KEY (kind, id)
);
CREATE INDEX entities_updated ON entities(updated_at);

CREATE VIRTUAL TABLE entities_fts USING fts5(search_norm, content='entities', content_rowid='rowid');
CREATE TRIGGER entities_ai AFTER INSERT ON entities BEGIN
  INSERT INTO entities_fts(rowid, search_norm) VALUES (new.rowid, new.search_norm);
END;
CREATE TRIGGER entities_ad AFTER DELETE ON entities BEGIN
  INSERT INTO entities_fts(entities_fts, rowid, search_norm) VALUES ('delete', old.rowid, old.search_norm);
END;
CREATE TRIGGER entities_au AFTER UPDATE OF search_norm ON entities BEGIN
  INSERT INTO entities_fts(entities_fts, rowid, search_norm) VALUES ('delete', old.rowid, old.search_norm);
  INSERT INTO entities_fts(rowid, search_norm) VALUES (new.rowid, new.search_norm);
END;

-- Bookkeeping: last pack applied per feed, last sync and publication of a metanode...
CREATE TABLE meta_state (
  key   TEXT PRIMARY KEY,
  value TEXT NOT NULL
);
