-- Releases of a period asked to the providers for the calendar, also those that are not in the
-- library: movie releases per country and kind, and episodes airing. Refreshing a period
-- replaces its rows of the kinds refreshed.
CREATE TABLE calendar_releases (
  id            INTEGER PRIMARY KEY,
  kind          TEXT NOT NULL,              -- movie | tv
  tmdb_id       TEXT NOT NULL,
  title         TEXT NOT NULL,
  year          INTEGER NOT NULL DEFAULT 0,
  day           TEXT NOT NULL,              -- YYYY-MM-DD
  what          TEXT NOT NULL,              -- theatrical | digital | physical | airs
  country       TEXT NOT NULL DEFAULT '',   -- movies: ISO 3166-1; series: ''
  season        INTEGER NOT NULL DEFAULT 0,
  episode       INTEGER NOT NULL DEFAULT 0,
  episode_title TEXT NOT NULL DEFAULT '',
  poster        TEXT NOT NULL DEFAULT '',
  popularity    REAL NOT NULL DEFAULT 0,
  fetched_at    INTEGER NOT NULL DEFAULT (unixepoch()),
  UNIQUE (kind, tmdb_id, day, what, country, season, episode)
);
CREATE INDEX calendar_releases_day ON calendar_releases(day);
