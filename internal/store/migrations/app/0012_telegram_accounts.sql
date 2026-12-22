-- Several Telegram accounts: each one has its session file in /config/telegram and, when
-- set, its own application credentials (empty: those of config.yaml). AUTOINCREMENT keeps the
-- id of a deleted account from being given to a new one (channels and cached access hashes
-- are keyed by it).
CREATE TABLE telegram_accounts (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  name       TEXT NOT NULL UNIQUE,
  phone      TEXT NOT NULL DEFAULT '',
  api_id     INTEGER NOT NULL DEFAULT 0,
  api_hash   TEXT NOT NULL DEFAULT '',
  session    TEXT NOT NULL UNIQUE,
  created_at INTEGER NOT NULL DEFAULT (unixepoch())
);

-- The single account of earlier versions (main.session, credentials entered from the web)
-- becomes account 1. With config.yaml credentials it is added at start-up when its session
-- file exists.
INSERT INTO telegram_accounts (name, api_id, api_hash, session)
SELECT 'Telegram',
       CAST(COALESCE((SELECT value FROM settings WHERE key = 'telegram_api_id'), '0') AS INTEGER),
       value, 'main.session'
FROM settings WHERE key = 'telegram_api_hash' AND value <> '';

DELETE FROM settings WHERE key = 'telegram_api_hash';
