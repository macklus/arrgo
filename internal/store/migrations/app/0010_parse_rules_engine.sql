-- Parse rules run by the Sonarr/Radarr parser port (.NET regex dialect) besides arrgo's own.
ALTER TABLE parse_rules ADD COLUMN engine TEXT NOT NULL DEFAULT ''; -- '' arrgo (RE2) | sonarr | radarr
