-- Iteration 8: index packs received or produced by this instance.
CREATE TABLE packs (
  id          INTEGER PRIMARY KEY,
  file        TEXT NOT NULL,                 -- path under /config/packs
  direction   TEXT NOT NULL,                 -- incoming | outgoing
  kind        TEXT NOT NULL,                 -- index | metadata
  source      TEXT NOT NULL,                 -- e.g. tg:1001234567890
  publisher   TEXT NOT NULL DEFAULT '',
  pubkey      TEXT NOT NULL DEFAULT '',
  from_ref    TEXT NOT NULL DEFAULT '',
  to_ref      TEXT NOT NULL DEFAULT '',
  count       INTEGER NOT NULL DEFAULT 0,
  origin      TEXT NOT NULL DEFAULT '',      -- upload | url | channel | export
  status      TEXT NOT NULL,                 -- pending | imported | rejected | exported
  error       TEXT NOT NULL DEFAULT '',
  created_at  INTEGER NOT NULL DEFAULT (unixepoch())
);
ALTER TABLE publishers ADD COLUMN first_seen INTEGER NOT NULL DEFAULT 0;
