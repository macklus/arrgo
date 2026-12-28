-- The calendar asks for the episodes airing in a month: an index on their air date spares a
-- scan of every episode (EpisodesAiring uses this very expression).
CREATE INDEX entities_air_date ON entities(json_extract(extra_json, '$.air_date'));
