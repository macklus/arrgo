-- cache.db: disposable.

CREATE TABLE http_cache (
  key        TEXT PRIMARY KEY,      -- provider + url
  body       BLOB NOT NULL,
  etag       TEXT,
  expires_at INTEGER NOT NULL
);

CREATE TABLE fetch_sessions (       -- trawl / tls-client cookies per domain
  domain       TEXT PRIMARY KEY,
  tier         INTEGER NOT NULL,    -- lowest tier that worked
  cookies_json TEXT,
  user_agent   TEXT,
  expires_at   INTEGER
);
