-- Torrents a failed or cancelled job would have removed from the download client before the
-- minimum seeding of their source (private trackers' hit-and-run rules): kept there, and removed
-- by the seeding cleanup once they have seeded that long.
CREATE TABLE seed_holds (
  client     TEXT NOT NULL,
  client_ref TEXT NOT NULL,
  title      TEXT NOT NULL DEFAULT '',
  min_days   INTEGER NOT NULL,
  created_at INTEGER NOT NULL DEFAULT (unixepoch()),
  PRIMARY KEY (client, client_ref)
);
