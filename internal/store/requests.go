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

// Request statuses.
const (
	RequestPending   = "pending"
	RequestApproved  = "approved"
	RequestDeclined  = "declined"
	RequestAvailable = "available"
)

// Request is a row of media_requests.
type Request struct {
	ID         int64
	UserID     int64
	Username   string
	Kind       core.MediaKind
	ProviderID string // "tmdb:438631", or "" for requests by hand
	Title      string
	Year       int
	Extra      map[string]string
	Status     string
	EntityID   int64
	DecidedBy  string
	DecidedAt  time.Time
	Note       string
	CreatedAt  time.Time
}

const requestCols = `r.id, r.user_id, coalesce(u.username, ''), r.kind, r.provider_id, r.title, r.year, r.extra_json, r.status,
	coalesce(r.entity_id, 0), coalesce(d.username, ''), coalesce(r.decided_at, 0), r.note, r.created_at`

const requestFrom = ` FROM media_requests r LEFT JOIN users u ON u.id = r.user_id LEFT JOIN users d ON d.id = r.decided_by`

func scanRequest(sc interface{ Scan(...any) error }) (Request, error) {
	var r Request
	var extra string
	var decided, created int64
	err := sc.Scan(&r.ID, &r.UserID, &r.Username, &r.Kind, &r.ProviderID, &r.Title, &r.Year, &extra, &r.Status,
		&r.EntityID, &r.DecidedBy, &decided, &r.Note, &created)
	if err != nil {
		return r, err
	}
	_ = json.Unmarshal([]byte(extra), &r.Extra)
	if r.Extra == nil {
		r.Extra = map[string]string{}
	}
	if decided > 0 {
		r.DecidedAt = time.Unix(decided, 0)
	}
	r.CreatedAt = time.Unix(created, 0)
	return r, nil
}

// CreateRequest stores a pending request. A user cannot request the same item twice while
// a previous request is still open.
func (a App) CreateRequest(ctx context.Context, r Request) (int64, error) {
	if r.ProviderID != "" {
		var n int
		a.R.QueryRowContext(ctx, `SELECT count(*) FROM media_requests WHERE kind = ? AND provider_id = ? AND status IN ('pending', 'approved')`,
			r.Kind, r.ProviderID).Scan(&n)
		if n > 0 {
			return 0, errors.New("this has already been requested")
		}
	}
	res, err := a.W.ExecContext(ctx, `INSERT INTO media_requests(user_id, kind, provider_id, title, year, extra_json, status)
		VALUES (?, ?, ?, ?, ?, ?, 'pending')`, r.UserID, r.Kind, r.ProviderID, r.Title, r.Year, jsonOf(r.Extra))
	if err != nil {
		return 0, fmt.Errorf("create request: %w", err)
	}
	return res.LastInsertId()
}

// Request returns one request.
func (a App) Request(ctx context.Context, id int64) (Request, error) {
	r, err := scanRequest(a.R.QueryRowContext(ctx, `SELECT `+requestCols+requestFrom+` WHERE r.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return r, core.ErrNotFound
	}
	return r, err
}

// Requests lists requests, newest first; userID 0 = everybody, status "" = all.
func (a App) Requests(ctx context.Context, userID int64, status string) ([]Request, error) {
	q := `SELECT ` + requestCols + requestFrom + ` WHERE (? = 0 OR r.user_id = ?) AND (? = '' OR r.status = ?) ORDER BY r.id DESC LIMIT 500`
	rows, err := a.R.QueryContext(ctx, q, userID, userID, status, status)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Request
	for rows.Next() {
		r, err := scanRequest(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// DecideRequest records an approval or a decline.
func (a App) DecideRequest(ctx context.Context, id int64, status string, by, entityID int64, note string) error {
	_, err := a.W.ExecContext(ctx, `UPDATE media_requests SET status = ?, decided_by = ?, decided_at = unixepoch(), entity_id = ?, note = ? WHERE id = ?`,
		status, nullID(by), nullID(entityID), note, id)
	return err
}

// SetRequestStatus changes only the status (e.g. approved → available).
func (a App) SetRequestStatus(ctx context.Context, id int64, status string) error {
	_, err := a.W.ExecContext(ctx, `UPDATE media_requests SET status = ? WHERE id = ?`, status, id)
	return err
}

// DeleteRequest removes a request.
func (a App) DeleteRequest(ctx context.Context, id int64) error {
	_, err := a.W.ExecContext(ctx, `DELETE FROM media_requests WHERE id = ?`, id)
	return err
}

// SetAutoApprove changes whether a user's requests are approved without an admin.
func (a App) SetAutoApprove(ctx context.Context, userID int64, on bool) error {
	_, err := a.W.ExecContext(ctx, `UPDATE users SET auto_approve = ? WHERE id = ?`, on, userID)
	return err
}

// AutoApprove reports the auto-approve flag of a user.
func (a App) AutoApprove(ctx context.Context, userID int64) bool {
	var on bool
	a.R.QueryRowContext(ctx, `SELECT auto_approve FROM users WHERE id = ?`, userID).Scan(&on)
	return on
}
