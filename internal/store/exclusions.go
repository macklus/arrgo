package store

import (
	"context"
	"time"

	"github.com/macklus/arrgo/internal/core"
)

// Exclusion is an item import lists must never add.
type Exclusion struct {
	ID        int64
	Kind      core.MediaKind
	Key       string // provider:id
	Title     string
	CreatedAt time.Time
}

// Exclude adds an item to the exclusion list.
func (a App) Exclude(ctx context.Context, kind core.MediaKind, key, title string) error {
	_, err := a.W.ExecContext(ctx, `INSERT OR IGNORE INTO exclusions(kind, key, title) VALUES (?, ?, ?)`, kind, key, title)
	return err
}

// Excluded reports whether any of the keys is excluded.
func (a App) Excluded(ctx context.Context, kind core.MediaKind, keys ...string) bool {
	for _, k := range keys {
		var n int
		a.R.QueryRowContext(ctx, `SELECT count(*) FROM exclusions WHERE kind = ? AND key = ?`, kind, k).Scan(&n)
		if n > 0 {
			return true
		}
	}
	return false
}

// Exclusions lists the exclusion list.
func (a App) Exclusions(ctx context.Context) ([]Exclusion, error) {
	rows, err := a.R.QueryContext(ctx, `SELECT id, kind, key, title, created_at FROM exclusions ORDER BY id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Exclusion
	for rows.Next() {
		var e Exclusion
		var at int64
		if err := rows.Scan(&e.ID, &e.Kind, &e.Key, &e.Title, &at); err != nil {
			return nil, err
		}
		e.CreatedAt = time.Unix(at, 0)
		out = append(out, e)
	}
	return out, rows.Err()
}

// DeleteExclusion removes an entry.
func (a App) DeleteExclusion(ctx context.Context, id int64) error {
	_, err := a.W.ExecContext(ctx, `DELETE FROM exclusions WHERE id = ?`, id)
	return err
}
