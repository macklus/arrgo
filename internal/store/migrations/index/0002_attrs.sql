-- Iteration 2: extra item attributes and first-seen time for the delay profile.
ALTER TABLE items ADD COLUMN seeders INTEGER NOT NULL DEFAULT 0;
ALTER TABLE items ADD COLUMN info_url TEXT NOT NULL DEFAULT '';
ALTER TABLE items ADD COLUMN proper INTEGER NOT NULL DEFAULT 0;
ALTER TABLE items ADD COLUMN extra_json TEXT NOT NULL DEFAULT '{}';
ALTER TABLE items ADD COLUMN seen_at INTEGER NOT NULL DEFAULT 0;
CREATE INDEX items_seen ON items(seen_at);
