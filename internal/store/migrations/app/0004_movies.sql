-- Iteration 2: download clients, media servers, richer entities and jobs.

CREATE TABLE download_clients (
  id          INTEGER PRIMARY KEY,
  name        TEXT NOT NULL UNIQUE,
  type        TEXT NOT NULL,            -- qbittorrent | sabnzbd | nzbget | http | telegram
  config_json TEXT NOT NULL DEFAULT '{}',
  priority    INTEGER NOT NULL DEFAULT 1,
  enabled     INTEGER NOT NULL DEFAULT 1
);

CREATE TABLE media_servers (
  id          INTEGER PRIMARY KEY,
  name        TEXT NOT NULL UNIQUE,
  type        TEXT NOT NULL,            -- plex | jellyfin | emby | kodi
  config_json TEXT NOT NULL DEFAULT '{}',
  enabled     INTEGER NOT NULL DEFAULT 1
);

ALTER TABLE entities ADD COLUMN title_norm TEXT NOT NULL DEFAULT '';
ALTER TABLE entities ADD COLUMN overview TEXT NOT NULL DEFAULT '';
ALTER TABLE entities ADD COLUMN extra_json TEXT NOT NULL DEFAULT '{}';
ALTER TABLE entities ADD COLUMN path TEXT NOT NULL DEFAULT '';   -- folder inside the root folder
CREATE INDEX entities_title ON entities(kind, title_norm);

ALTER TABLE jobs ADD COLUMN kind TEXT NOT NULL DEFAULT '';
ALTER TABLE jobs ADD COLUMN progress REAL NOT NULL DEFAULT 0;
ALTER TABLE jobs ADD COLUMN attempts INTEGER NOT NULL DEFAULT 0;
ALTER TABLE jobs ADD COLUMN created_at INTEGER NOT NULL DEFAULT 0;
ALTER TABLE jobs ADD COLUMN progress_at INTEGER NOT NULL DEFAULT 0; -- last time progress moved
ALTER TABLE jobs ADD COLUMN files_json TEXT NOT NULL DEFAULT '[]';
ALTER TABLE jobs ADD COLUMN imported_json TEXT NOT NULL DEFAULT '[]';
ALTER TABLE jobs ADD COLUMN wait_until INTEGER NOT NULL DEFAULT 0;  -- delay profile / retry back-off
CREATE INDEX jobs_entity ON jobs(entity_id, state);

ALTER TABLE blocklist ADD COLUMN entity_id INTEGER;

ALTER TABLE history ADD COLUMN title TEXT NOT NULL DEFAULT '';
CREATE INDEX history_at ON history(at);

CREATE TABLE notifiers (
  id          INTEGER PRIMARY KEY,
  name        TEXT NOT NULL UNIQUE,
  type        TEXT NOT NULL,            -- telegram | discord | ntfy | gotify | email | webhook | script
  config_json TEXT NOT NULL DEFAULT '{}',
  events_json TEXT NOT NULL DEFAULT '[]',
  enabled     INTEGER NOT NULL DEFAULT 1
);
