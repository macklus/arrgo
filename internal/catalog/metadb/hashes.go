package metadb

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/macklus/arrgo/internal/core"
)

// ROMHash is a known dump of a game file (No-Intro / Redump).
type ROMHash struct {
	SHA1, CRC string
	Size      int64
	Kind      core.MediaKind
	ID        string // entity id in this catalog
	Name      string // file name in the DAT
}

// SetHashes replaces the hashes of the given entities.
func (d *DB) SetHashes(ctx context.Context, kind core.MediaKind, ids []string, hs []ROMHash) error {
	return d.Tx(ctx, func(tx *sql.Tx) error {
		for _, id := range ids {
			if _, err := tx.ExecContext(ctx, `DELETE FROM rom_hashes WHERE kind = ? AND id = ?`, kind, id); err != nil {
				return err
			}
		}
		for _, h := range hs {
			if _, err := tx.ExecContext(ctx, `INSERT INTO rom_hashes(sha1, crc, size, kind, id, name) VALUES (?, ?, ?, ?, ?, ?)`,
				strings.ToLower(h.SHA1), strings.ToLower(h.CRC), h.Size, h.Kind, h.ID, h.Name); err != nil {
				return err
			}
		}
		return nil
	})
}

// ByHash returns the entity id of a dump by SHA-1, or by CRC32 and size ("" = unknown).
func (d *DB) ByHash(ctx context.Context, sha1, crc string, size int64) (string, error) {
	var id string
	err := d.R.QueryRowContext(ctx, `SELECT id FROM rom_hashes WHERE sha1 = ? AND sha1 != '' LIMIT 1`, strings.ToLower(sha1)).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) && crc != "" {
		err = d.R.QueryRowContext(ctx, `SELECT id FROM rom_hashes WHERE crc = ? AND size = ? LIMIT 1`, strings.ToLower(crc), size).Scan(&id)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return id, err
}

// PruneHashes removes the hashes of entities no longer in the catalog (after a sweep).
func (d *DB) PruneHashes(ctx context.Context) error {
	_, err := d.W.ExecContext(ctx, `DELETE FROM rom_hashes WHERE NOT EXISTS
		(SELECT 1 FROM entities e WHERE e.kind = rom_hashes.kind AND e.id = rom_hashes.id)`)
	return err
}
