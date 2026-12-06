-- Users, web sessions (scs) and per-user API tokens.

CREATE TABLE users (
  id            INTEGER PRIMARY KEY,
  username      TEXT NOT NULL UNIQUE COLLATE NOCASE,
  password_hash TEXT NOT NULL,              -- argon2id in PHC format
  role          TEXT NOT NULL DEFAULT 'user', -- admin | user | viewer
  disabled      INTEGER NOT NULL DEFAULT 0,
  created_at    INTEGER NOT NULL DEFAULT (unixepoch()),
  last_login_at INTEGER
);

-- Schema expected by scs (alexedwards/scs) for its SQL store.
CREATE TABLE sessions (
  token  TEXT PRIMARY KEY,
  data   BLOB NOT NULL,
  expiry REAL NOT NULL                       -- julianday
);
CREATE INDEX sessions_expiry ON sessions(expiry);

CREATE TABLE api_tokens (
  id           INTEGER PRIMARY KEY,
  user_id      INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  name         TEXT NOT NULL,
  token_hash   TEXT NOT NULL UNIQUE,         -- sha256 of the token; the token is only shown when created
  created_at   INTEGER NOT NULL DEFAULT (unixepoch()),
  last_used_at INTEGER
);

-- User requests (Seerr style): a user requests, an admin approves or it is auto-approved.
CREATE TABLE media_requests (
  id          INTEGER PRIMARY KEY,
  user_id     INTEGER NOT NULL REFERENCES users(id),
  kind        TEXT NOT NULL,
  provider_id TEXT NOT NULL,                 -- e.g. tmdb:438631
  status      TEXT NOT NULL DEFAULT 'pending', -- pending | approved | declined | available
  entity_id   INTEGER REFERENCES entities(id),
  created_at  INTEGER NOT NULL DEFAULT (unixepoch())
);
