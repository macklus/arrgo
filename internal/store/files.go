package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/macklus/arrgo/internal/core"
)

// LibraryFile is a row of library_files.
type LibraryFile struct {
	ID         int64
	RootID     int64
	RelPath    string
	Size       int64
	MTime      int64
	Inode      uint64
	PHash      string
	EntityID   int64
	Quality    string
	Probe      string // ffprobe summary as JSON
	Status     string // matched | unmapped | missing
	LastSeenAt time.Time
}

const fileCols = `id, root_id, rel_path, size, mtime, coalesce(inode, 0), coalesce(phash, ''), coalesce(entity_id, 0),
	coalesce(quality, ''), coalesce(probe_json, ''), status, last_seen_at`

func scanFile(sc interface{ Scan(...any) error }) (LibraryFile, error) {
	var f LibraryFile
	var seen int64
	err := sc.Scan(&f.ID, &f.RootID, &f.RelPath, &f.Size, &f.MTime, &f.Inode, &f.PHash, &f.EntityID, &f.Quality, &f.Probe, &f.Status, &seen)
	f.LastSeenAt = time.Unix(seen, 0)
	return f, err
}

// UpsertFile inserts or updates a library file by (root, rel_path).
func (a App) UpsertFile(ctx context.Context, f LibraryFile) (int64, error) {
	if f.Status == "" {
		f.Status = "unmapped"
		if f.EntityID > 0 {
			f.Status = "matched"
		}
	}
	var id int64
	err := a.W.QueryRowContext(ctx, `INSERT INTO library_files(root_id, rel_path, size, mtime, inode, phash, entity_id, quality, probe_json, status, last_seen_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, unixepoch())
		ON CONFLICT(root_id, rel_path) DO UPDATE SET size = excluded.size, mtime = excluded.mtime, inode = excluded.inode,
			phash = coalesce(nullif(excluded.phash, ''), library_files.phash),
			entity_id = coalesce(excluded.entity_id, library_files.entity_id),
			quality = coalesce(nullif(excluded.quality, ''), library_files.quality),
			probe_json = coalesce(nullif(excluded.probe_json, ''), library_files.probe_json),
			status = excluded.status, last_seen_at = unixepoch()
		RETURNING id`,
		f.RootID, f.RelPath, f.Size, f.MTime, int64(f.Inode), f.PHash, nullID(f.EntityID), f.Quality, f.Probe, f.Status).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("upsert file %s: %w", f.RelPath, err)
	}
	return id, nil
}

// FilesForEntity lists the matched files of an entity (and of its children), including
// multi-episode files linked to it.
func (a App) FilesForEntity(ctx context.Context, entityID int64) ([]LibraryFile, error) {
	return a.queryFiles(ctx, `SELECT `+fileCols+` FROM library_files WHERE status = 'matched'
		AND (entity_id = ? OR entity_id IN (SELECT id FROM entities WHERE parent_id = ?)
		     OR id IN (SELECT file_id FROM file_links WHERE entity_id = ?)) ORDER BY rel_path`, entityID, entityID, entityID)
}

// LinkFile attaches a file to another entity (multi-episode files).
func (a App) LinkFile(ctx context.Context, fileID, entityID int64) error {
	_, err := a.W.ExecContext(ctx, `INSERT OR IGNORE INTO file_links(file_id, entity_id) VALUES (?, ?)`, fileID, entityID)
	return err
}

// FileByPath returns the file stored at a path of a root folder.
func (a App) FileByPath(ctx context.Context, rootID int64, rel string) (LibraryFile, error) {
	f, err := scanFile(a.R.QueryRowContext(ctx, `SELECT `+fileCols+` FROM library_files WHERE root_id = ? AND rel_path = ?`, rootID, rel))
	if errors.Is(err, sql.ErrNoRows) {
		return f, core.ErrNotFound
	}
	return f, err
}

// FilesInRoot lists every file known in a root folder.
func (a App) FilesInRoot(ctx context.Context, rootID int64) ([]LibraryFile, error) {
	return a.queryFiles(ctx, `SELECT `+fileCols+` FROM library_files WHERE root_id = ? ORDER BY rel_path`, rootID)
}

// FilesByStatus lists files with a status (unmapped, missing...).
func (a App) FilesByStatus(ctx context.Context, status string, limit int) ([]LibraryFile, error) {
	return a.queryFiles(ctx, fmt.Sprintf(`SELECT `+fileCols+` FROM library_files WHERE status = ? ORDER BY rel_path LIMIT %d`, max(limit, 1)), status)
}

func (a App) queryFiles(ctx context.Context, q string, args ...any) ([]LibraryFile, error) {
	rows, err := a.R.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []LibraryFile
	for rows.Next() {
		f, err := scanFile(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// File returns one library file.
func (a App) File(ctx context.Context, id int64) (LibraryFile, error) {
	f, err := scanFile(a.R.QueryRowContext(ctx, `SELECT `+fileCols+` FROM library_files WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return f, core.ErrNotFound
	}
	return f, err
}

// SetFileStatus changes the status (and optionally the entity) of a file.
func (a App) SetFileStatus(ctx context.Context, id int64, status string, entityID int64) error {
	_, err := a.W.ExecContext(ctx, `UPDATE library_files SET status = ?, entity_id = ? WHERE id = ?`, status, nullID(entityID), id)
	return err
}

// SetFileProbe stores the probe result and the real quality of a file.
func (a App) SetFileProbe(ctx context.Context, id int64, probe, quality string) error {
	_, err := a.W.ExecContext(ctx, `UPDATE library_files SET probe_json = ?, quality = coalesce(nullif(?, ''), quality) WHERE id = ?`, probe, quality, id)
	return err
}

// DeleteFile removes a library file row.
func (a App) DeleteFile(ctx context.Context, id int64) error {
	_, err := a.W.ExecContext(ctx, `DELETE FROM library_files WHERE id = ?`, id)
	return err
}

// BestQuality returns the quality of the matched file of an entity ("" when it has none).
// With several files (should not happen for movies) the first one wins.
func (a App) BestQuality(ctx context.Context, entityID int64) string {
	var q string
	a.R.QueryRowContext(ctx, `SELECT coalesce(quality, '') FROM library_files WHERE status = 'matched'
		AND (entity_id = ? OR id IN (SELECT file_id FROM file_links WHERE entity_id = ?)) ORDER BY size DESC LIMIT 1`, entityID, entityID).Scan(&q)
	return q
}

// HasFile reports whether an entity has a matched file.
// WithFiles returns which of the entities have a matched file (as HasFile, in one query).
func (a App) WithFiles(ctx context.Context, ids []int64) (map[int64]bool, error) {
	out := map[int64]bool{}
	if len(ids) == 0 {
		return out, nil
	}
	b, _ := json.Marshal(ids)
	rows, err := a.R.QueryContext(ctx, `SELECT entity_id FROM library_files WHERE status = 'matched' AND entity_id IN (SELECT value FROM json_each(?))
		UNION SELECT l.entity_id FROM file_links l JOIN library_files f ON f.id = l.file_id
		WHERE f.status = 'matched' AND l.entity_id IN (SELECT value FROM json_each(?))`, string(b), string(b))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

func (a App) HasFile(ctx context.Context, entityID int64) bool {
	var n int
	a.R.QueryRowContext(ctx, `SELECT count(*) FROM library_files WHERE status = 'matched'
		AND (entity_id = ? OR id IN (SELECT file_id FROM file_links WHERE entity_id = ?))`, entityID, entityID).Scan(&n)
	return n > 0
}

// CountFilesByStatus counts the files in a status (matched, unmapped, missing).
func (a App) CountFilesByStatus(ctx context.Context, status string) int {
	var n int
	a.R.QueryRowContext(ctx, `SELECT count(*) FROM library_files WHERE status = ?`, status).Scan(&n)
	return n
}

// CountFilesInRoot counts the files recorded in a root folder (missing ones too).
func (a App) CountFilesInRoot(ctx context.Context, rootID int64) int {
	var n int
	a.R.QueryRowContext(ctx, `SELECT count(*) FROM library_files WHERE root_id = ?`, rootID).Scan(&n)
	return n
}
