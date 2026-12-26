package store

import (
	"context"
	"time"
)

// SeedHold is a torrent kept in its download client until it has seeded MinDays.
type SeedHold struct {
	Client, ClientRef, Title string
	MinDays                  int
	CreatedAt                time.Time
}

// HoldSeeding keeps a torrent in its client instead of removing it now.
func (a App) HoldSeeding(ctx context.Context, h SeedHold) error {
	_, err := a.W.ExecContext(ctx, `INSERT INTO seed_holds(client, client_ref, title, min_days) VALUES (?, ?, ?, ?)
		ON CONFLICT(client, client_ref) DO UPDATE SET min_days = max(min_days, excluded.min_days)`, h.Client, h.ClientRef, h.Title, h.MinDays)
	return err
}

// SeedHolds lists the torrents kept for seeding.
func (a App) SeedHolds(ctx context.Context) ([]SeedHold, error) {
	rows, err := a.R.QueryContext(ctx, `SELECT client, client_ref, title, min_days, created_at FROM seed_holds ORDER BY created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SeedHold
	for rows.Next() {
		var h SeedHold
		var at int64
		if err := rows.Scan(&h.Client, &h.ClientRef, &h.Title, &h.MinDays, &at); err != nil {
			return nil, err
		}
		h.CreatedAt = time.Unix(at, 0)
		out = append(out, h)
	}
	return out, rows.Err()
}

// DropSeedHold forgets a kept torrent (removed, or gone from its client).
func (a App) DropSeedHold(ctx context.Context, client, ref string) error {
	_, err := a.W.ExecContext(ctx, `DELETE FROM seed_holds WHERE client = ? AND client_ref = ?`, client, ref)
	return err
}
