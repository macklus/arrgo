package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// Setting returns a setting or def when it is not set.
func (a App) Setting(ctx context.Context, key, def string) string {
	var v string
	err := a.R.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) || err != nil {
		return def
	}
	return v
}

// SetSetting stores a setting; an empty value deletes it.
func (a App) SetSetting(ctx context.Context, key, value string) error {
	var err error
	if value == "" {
		_, err = a.W.ExecContext(ctx, `DELETE FROM settings WHERE key = ?`, key)
	} else {
		_, err = a.W.ExecContext(ctx, `INSERT INTO settings(key, value) VALUES (?, ?)
			ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value)
	}
	if err != nil {
		return fmt.Errorf("set setting %s: %w", key, err)
	}
	return nil
}
