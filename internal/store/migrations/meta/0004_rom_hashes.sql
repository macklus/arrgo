-- ROM and disc hashes of a games catalog (No-Intro / Redump DATs): an imported file whose
-- SHA-1 (or CRC32 and size) is listed here is a verified dump of that game.
CREATE TABLE IF NOT EXISTS rom_hashes (
    sha1     TEXT NOT NULL DEFAULT '',
    crc      TEXT NOT NULL DEFAULT '',
    size     INTEGER NOT NULL DEFAULT 0,
    kind     TEXT NOT NULL,
    id       TEXT NOT NULL,
    name     TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS rom_hashes_sha1 ON rom_hashes(sha1);
CREATE INDEX IF NOT EXISTS rom_hashes_crc ON rom_hashes(crc, size);
CREATE INDEX IF NOT EXISTS rom_hashes_entity ON rom_hashes(kind, id);
