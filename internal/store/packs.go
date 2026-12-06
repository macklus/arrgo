package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/macklus/arrgo/internal/core"
)

// PackRow is a row of packs.
type PackRow struct {
	ID        int64
	File      string
	Direction string
	Kind      string
	Source    string
	Publisher string
	PubKey    string
	From, To  string
	Count     int
	Origin    string
	Status    string
	Error     string
	CreatedAt time.Time
}

const packCols = `id, file, direction, kind, source, publisher, pubkey, from_ref, to_ref, count, origin, status, error, created_at`

func scanPack(sc interface{ Scan(...any) error }) (PackRow, error) {
	var p PackRow
	var created int64
	err := sc.Scan(&p.ID, &p.File, &p.Direction, &p.Kind, &p.Source, &p.Publisher, &p.PubKey, &p.From, &p.To, &p.Count, &p.Origin, &p.Status, &p.Error, &created)
	p.CreatedAt = time.Unix(created, 0)
	return p, err
}

// SavePack inserts (ID 0) or updates a pack row.
func (a App) SavePack(ctx context.Context, p PackRow) (int64, error) {
	if p.ID == 0 {
		res, err := a.W.ExecContext(ctx, `INSERT INTO packs(file, direction, kind, source, publisher, pubkey, from_ref, to_ref, count, origin, status, error)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, p.File, p.Direction, p.Kind, p.Source, p.Publisher, p.PubKey, p.From, p.To, p.Count, p.Origin, p.Status, p.Error)
		if err != nil {
			return 0, err
		}
		return res.LastInsertId()
	}
	_, err := a.W.ExecContext(ctx, `UPDATE packs SET status = ?, error = ? WHERE id = ?`, p.Status, p.Error, p.ID)
	return p.ID, err
}

// Pack returns one pack.
func (a App) Pack(ctx context.Context, id int64) (PackRow, error) {
	p, err := scanPack(a.R.QueryRowContext(ctx, `SELECT `+packCols+` FROM packs WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return p, core.ErrNotFound
	}
	return p, err
}

// Packs lists packs, newest first.
func (a App) Packs(ctx context.Context, direction string, limit int) ([]PackRow, error) {
	rows, err := a.R.QueryContext(ctx, `SELECT `+packCols+` FROM packs WHERE ? = '' OR direction = ? ORDER BY id DESC LIMIT ?`, direction, direction, max(limit, 1))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PackRow
	for rows.Next() {
		p, err := scanPack(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// Publisher is a pack signer known to this instance.
type Publisher struct {
	PubKey    string
	Name      string
	Trust     string // ask | auto | blocked
	FirstSeen time.Time
}

// Publisher returns a publisher by key.
func (a App) Publisher(ctx context.Context, pubkey string) (Publisher, error) {
	var p Publisher
	var first int64
	err := a.R.QueryRowContext(ctx, `SELECT pubkey, name, trust, first_seen FROM publishers WHERE pubkey = ?`, pubkey).Scan(&p.PubKey, &p.Name, &p.Trust, &first)
	if errors.Is(err, sql.ErrNoRows) {
		return p, core.ErrNotFound
	}
	p.FirstSeen = time.Unix(first, 0)
	return p, err
}

// PublisherByName returns a publisher by its name.
func (a App) PublisherByName(ctx context.Context, name string) (Publisher, error) {
	var p Publisher
	var first int64
	err := a.R.QueryRowContext(ctx, `SELECT pubkey, name, trust, first_seen FROM publishers WHERE name = ?`, name).Scan(&p.PubKey, &p.Name, &p.Trust, &first)
	if errors.Is(err, sql.ErrNoRows) {
		return p, core.ErrNotFound
	}
	p.FirstSeen = time.Unix(first, 0)
	return p, err
}

// SavePublisher inserts or updates a publisher.
func (a App) SavePublisher(ctx context.Context, p Publisher) error {
	_, err := a.W.ExecContext(ctx, `INSERT INTO publishers(pubkey, name, trust, first_seen) VALUES (?, ?, ?, unixepoch())
		ON CONFLICT(pubkey) DO UPDATE SET trust = excluded.trust`, p.PubKey, p.Name, p.Trust)
	return err
}

// Publishers lists every known publisher.
func (a App) Publishers(ctx context.Context) ([]Publisher, error) {
	rows, err := a.R.QueryContext(ctx, `SELECT pubkey, name, trust, first_seen FROM publishers ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Publisher
	for rows.Next() {
		var p Publisher
		var first int64
		if err := rows.Scan(&p.PubKey, &p.Name, &p.Trust, &first); err != nil {
			return nil, err
		}
		p.FirstSeen = time.Unix(first, 0)
		out = append(out, p)
	}
	return out, rows.Err()
}
