package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/macklus/arrgo/internal/core"
)

const jobCols = `id, entity_id, kind, state, coalesce(release_json, ''), coalesce(client, ''), coalesce(client_ref, ''),
	coalesce(path, ''), coalesce(error, ''), progress, attempts, files_json, imported_json, wait_until, created_at, updated_at, progress_at`

// JobRow is a job with the bookkeeping fields the engine needs.
type JobRow struct {
	core.Job
	Attempts   int
	WaitUntil  time.Time
	ProgressAt time.Time
}

func scanJob(sc interface{ Scan(...any) error }) (JobRow, error) {
	var j JobRow
	var rel, files, imported string
	var wait, created, updated, progAt int64
	err := sc.Scan(&j.ID, &j.EntityID, &j.Kind, &j.State, &rel, &j.Client, &j.ClientRef, &j.Path, &j.Error,
		&j.Progress, &j.Attempts, &files, &imported, &wait, &created, &updated, &progAt)
	if err != nil {
		return j, err
	}
	if rel != "" {
		_ = json.Unmarshal([]byte(rel), &j.Release)
	}
	_ = json.Unmarshal([]byte(files), &j.Files)
	_ = json.Unmarshal([]byte(imported), &j.Imported)
	if wait > 0 {
		j.WaitUntil = time.Unix(wait, 0)
	}
	j.CreatedAt, j.UpdatedAt = time.Unix(created, 0), time.Unix(updated, 0)
	if progAt > 0 {
		j.ProgressAt = time.Unix(progAt, 0)
	}
	return j, nil
}

func listJSON(v []string) string {
	if len(v) == 0 {
		return "[]"
	}
	b, _ := json.Marshal(v)
	return string(b)
}

// CreateJob inserts a job in state wanted for an entity, unless it already has an active one.
// It returns the id of the active job either way.
func (a App) CreateJob(ctx context.Context, entityID int64, kind core.MediaKind) (int64, error) {
	if j, err := a.ActiveJob(ctx, entityID); err == nil {
		return j.ID, nil
	}
	res, err := a.W.ExecContext(ctx, `INSERT INTO jobs(entity_id, kind, state, created_at, updated_at) VALUES (?, ?, ?, unixepoch(), unixepoch())`,
		entityID, kind, core.StateWanted)
	if err != nil {
		return 0, fmt.Errorf("create job: %w", err)
	}
	return res.LastInsertId()
}

// SaveJob persists every mutable field of a job.
func (a App) SaveJob(ctx context.Context, j *JobRow) error {
	rel, _ := json.Marshal(j.Release)
	var wait int64
	if !j.WaitUntil.IsZero() {
		wait = j.WaitUntil.Unix()
	}
	var progAt int64
	if !j.ProgressAt.IsZero() {
		progAt = j.ProgressAt.Unix()
	}
	_, err := a.W.ExecContext(ctx, `UPDATE jobs SET state = ?, release_json = ?, client = ?, client_ref = ?, path = ?, error = ?,
		progress = ?, attempts = ?, files_json = ?, imported_json = ?, wait_until = ?, progress_at = ?, updated_at = unixepoch() WHERE id = ?`,
		j.State, string(rel), j.Client, j.ClientRef, j.Path, j.Error, j.Progress, j.Attempts,
		listJSON(j.Files), listJSON(j.Imported), wait, progAt, j.ID)
	if err != nil {
		return fmt.Errorf("save job %d: %w", j.ID, err)
	}
	return nil
}

// Job returns one job.
func (a App) Job(ctx context.Context, id int64) (JobRow, error) {
	j, err := scanJob(a.R.QueryRowContext(ctx, `SELECT `+jobCols+` FROM jobs WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return j, core.ErrNotFound
	}
	return j, err
}

// ActiveJob returns the non-final job of an entity.
func (a App) ActiveJob(ctx context.Context, entityID int64) (JobRow, error) {
	j, err := scanJob(a.R.QueryRowContext(ctx, `SELECT `+jobCols+` FROM jobs
		WHERE entity_id = ? AND state NOT IN ('imported', 'failed') ORDER BY id DESC LIMIT 1`, entityID))
	if errors.Is(err, sql.ErrNoRows) {
		return j, core.ErrNotFound
	}
	return j, err
}

// Jobs lists jobs in the given states (none = all), newest first.
// CountJobs counts the jobs in a state.
func (a App) CountJobs(ctx context.Context, state core.JobState) int {
	var n int
	a.R.QueryRowContext(ctx, `SELECT count(*) FROM jobs WHERE state = ?`, state).Scan(&n)
	return n
}

func (a App) Jobs(ctx context.Context, limit int, states ...core.JobState) ([]JobRow, error) {
	q := `SELECT ` + jobCols + ` FROM jobs`
	var args []any
	if len(states) > 0 {
		q += ` WHERE state IN (` + strings.TrimSuffix(strings.Repeat("?,", len(states)), ",") + `)`
		for _, s := range states {
			args = append(args, s)
		}
	}
	q += ` ORDER BY id DESC`
	if limit > 0 {
		q += fmt.Sprintf(" LIMIT %d", limit)
	}
	rows, err := a.R.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []JobRow
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

// JobsForEntity lists every job of an entity, newest first.
func (a App) JobsForEntity(ctx context.Context, entityID int64) ([]JobRow, error) {
	rows, err := a.R.QueryContext(ctx, `SELECT `+jobCols+` FROM jobs WHERE entity_id = ? ORDER BY id DESC`, entityID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []JobRow
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

// DeleteJob removes a job row.
func (a App) DeleteJob(ctx context.Context, id int64) error {
	_, err := a.W.ExecContext(ctx, `DELETE FROM jobs WHERE id = ?`, id)
	return err
}

// HistoryEntry is a row of history.
type HistoryEntry struct {
	ID       int64
	EntityID int64
	Event    string
	Title    string
	Data     map[string]string
	At       time.Time
}

// AddHistory records an event.
func (a App) AddHistory(ctx context.Context, entityID int64, event, title string, data map[string]string) error {
	_, err := a.W.ExecContext(ctx, `INSERT INTO history(entity_id, event, title, data_json) VALUES (?, ?, ?, ?)`,
		nullID(entityID), event, title, jsonOf(data))
	if err != nil {
		return fmt.Errorf("add history: %w", err)
	}
	return nil
}

// History lists events, newest first; entityID 0 = all.
func (a App) History(ctx context.Context, entityID int64, limit, offset int) ([]HistoryEntry, error) {
	q := `SELECT id, coalesce(entity_id, 0), event, title, coalesce(data_json, '{}'), at FROM history`
	var args []any
	if entityID > 0 {
		q += ` WHERE entity_id = ? OR entity_id IN (SELECT id FROM entities WHERE parent_id = ?)`
		args = append(args, entityID, entityID)
	}
	q += fmt.Sprintf(` ORDER BY id DESC LIMIT %d OFFSET %d`, max(limit, 1), max(offset, 0))
	rows, err := a.R.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []HistoryEntry
	for rows.Next() {
		var h HistoryEntry
		var data string
		var at int64
		if err := rows.Scan(&h.ID, &h.EntityID, &h.Event, &h.Title, &data, &at); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(data), &h.Data)
		h.At = time.Unix(at, 0)
		out = append(out, h)
	}
	return out, rows.Err()
}

// BlockEntry is a row of the blocklist.
type BlockEntry struct {
	ID       int64
	SourceID int64
	GUID     string
	Title    string
	Reason   string
	EntityID int64
	At       time.Time
}

// Block adds a release to the blocklist.
func (a App) Block(ctx context.Context, b BlockEntry) error {
	_, err := a.W.ExecContext(ctx, `INSERT INTO blocklist(source_id, guid, title, reason, entity_id) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(source_id, guid) DO UPDATE SET reason = excluded.reason, at = unixepoch()`,
		b.SourceID, b.GUID, b.Title, b.Reason, nullID(b.EntityID))
	if err != nil {
		return fmt.Errorf("block %s: %w", b.Title, err)
	}
	return nil
}

// Blocked reports whether a release is on the blocklist (by source+guid, or by exact title).
func (a App) Blocked(ctx context.Context, sourceID int64, guid, title string) bool {
	var n int
	a.R.QueryRowContext(ctx, `SELECT count(*) FROM blocklist WHERE (source_id = ? AND guid = ?) OR title = ?`, sourceID, guid, title).Scan(&n)
	return n > 0
}

// Blocklist lists blocked releases, newest first.
func (a App) Blocklist(ctx context.Context, limit int) ([]BlockEntry, error) {
	rows, err := a.R.QueryContext(ctx, fmt.Sprintf(`SELECT id, coalesce(source_id, 0), coalesce(guid, ''), title, coalesce(reason, ''), coalesce(entity_id, 0), at
		FROM blocklist ORDER BY at DESC, id DESC LIMIT %d`, max(limit, 1)))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []BlockEntry
	for rows.Next() {
		var b BlockEntry
		var at int64
		if err := rows.Scan(&b.ID, &b.SourceID, &b.GUID, &b.Title, &b.Reason, &b.EntityID, &at); err != nil {
			return nil, err
		}
		b.At = time.Unix(at, 0)
		out = append(out, b)
	}
	return out, rows.Err()
}

// Unblock removes a blocklist entry.
func (a App) Unblock(ctx context.Context, id int64) error {
	_, err := a.W.ExecContext(ctx, `DELETE FROM blocklist WHERE id = ?`, id)
	return err
}
