-- Usuarios, sesiones web (scs) y tokens de API por usuario.

CREATE TABLE users (
  id            INTEGER PRIMARY KEY,
  username      TEXT NOT NULL UNIQUE COLLATE NOCASE,
  password_hash TEXT NOT NULL,              -- argon2id en formato PHC
  role          TEXT NOT NULL DEFAULT 'user', -- admin | user | viewer
  disabled      INTEGER NOT NULL DEFAULT 0,
  created_at    INTEGER NOT NULL DEFAULT (unixepoch()),
  last_login_at INTEGER
);

-- Esquema que espera scs (alexedwards/scs) para su store SQL.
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
  token_hash   TEXT NOT NULL UNIQUE,         -- sha256 del token; el token solo se muestra al crearlo
  created_at   INTEGER NOT NULL DEFAULT (unixepoch()),
  last_used_at INTEGER
);

-- Peticiones de usuarios (tipo Seerr): un usuario pide, un admin aprueba o se aprueba solo.
CREATE TABLE media_requests (
  id          INTEGER PRIMARY KEY,
  user_id     INTEGER NOT NULL REFERENCES users(id),
  kind        TEXT NOT NULL,
  provider_id TEXT NOT NULL,                 -- p. ej. tmdb:438631
  status      TEXT NOT NULL DEFAULT 'pending', -- pending | approved | declined | available
  entity_id   INTEGER REFERENCES entities(id),
  created_at  INTEGER NOT NULL DEFAULT (unixepoch())
);
