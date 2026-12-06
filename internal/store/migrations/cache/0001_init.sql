-- cache.db: desechable.

CREATE TABLE http_cache (
  key        TEXT PRIMARY KEY,      -- proveedor + url
  body       BLOB NOT NULL,
  etag       TEXT,
  expires_at INTEGER NOT NULL
);

CREATE TABLE fetch_sessions (       -- cookies de trawl / tls-client por dominio
  domain       TEXT PRIMARY KEY,
  tier         INTEGER NOT NULL,    -- nivel mínimo que funcionó
  cookies_json TEXT,
  user_agent   TEXT,
  expires_at   INTEGER
);
