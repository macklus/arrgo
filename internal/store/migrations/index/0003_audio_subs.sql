-- Audio and subtitles parsed from release names (Available page columns and filters).
ALTER TABLE items ADD COLUMN audio TEXT NOT NULL DEFAULT '';
ALTER TABLE items ADD COLUMN subs TEXT NOT NULL DEFAULT '';
