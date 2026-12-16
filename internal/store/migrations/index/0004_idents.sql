-- Identification: what each indexed release is, in the metadata providers' terms.
-- A subject groups the releases of one title (kind|title|year|artist or author|platform):
-- the thousands of releases of a series are identified with one lookup.
ALTER TABLE items ADD COLUMN subject TEXT NOT NULL DEFAULT ''; -- '' = not computed yet, '-' = nothing to identify
CREATE INDEX items_subject ON items(subject);

CREATE TABLE idents (
  subject    TEXT PRIMARY KEY,
  kind       TEXT NOT NULL,              -- kind of what was found (a guessed movie may be a series)
  status     TEXT NOT NULL,              -- matched, none
  pkey       TEXT NOT NULL DEFAULT '',   -- "<provider>:<id>" to add it by: tmdb:603, mbid:…, tvmaze:82
  ids_json   TEXT NOT NULL DEFAULT '{}', -- every provider id known for it
  title      TEXT NOT NULL DEFAULT '',
  year       INTEGER NOT NULL DEFAULT 0,
  poster     TEXT NOT NULL DEFAULT '',
  via        TEXT NOT NULL DEFAULT '',   -- local (catalogs) or live (provider APIs)
  live       INTEGER NOT NULL DEFAULT 0, -- the live providers were asked too
  checked_at INTEGER NOT NULL
);
CREATE INDEX idents_pending ON idents(status, live, checked_at);

-- Every provider id of a matched subject, to find releases of a library item by its ids.
CREATE TABLE ident_ids (
  subject  TEXT NOT NULL,
  provider TEXT NOT NULL,
  pid      TEXT NOT NULL,
  PRIMARY KEY (provider, pid, subject)
);
CREATE INDEX ident_ids_subject ON ident_ids(subject);
