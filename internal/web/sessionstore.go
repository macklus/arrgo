package web

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/alexedwards/scs/v2"
)

// SQLiteStore implements scs.Store and scs.CtxStore over the sessions table of app.db.
// The official scs sqlite3store uses mattn (cgo); this one uses database/sql with modernc.
var (
	_ scs.Store    = (*SQLiteStore)(nil)
	_ scs.CtxStore = (*SQLiteStore)(nil)
)

type SQLiteStore struct {
	W *sql.DB // write (1 connection)
	R *sql.DB // read
}

func (s *SQLiteStore) Find(token string) ([]byte, bool, error) {
	return s.FindCtx(context.Background(), token)
}

func (s *SQLiteStore) FindCtx(ctx context.Context, token string) ([]byte, bool, error) {
	var b []byte
	err := s.R.QueryRowContext(ctx,
		`SELECT data FROM sessions WHERE token = ? AND julianday('now') < expiry`, token).Scan(&b)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	return b, err == nil, err
}

func (s *SQLiteStore) Commit(token string, b []byte, expiry time.Time) error {
	return s.CommitCtx(context.Background(), token, b, expiry)
}

func (s *SQLiteStore) CommitCtx(ctx context.Context, token string, b []byte, expiry time.Time) error {
	_, err := s.W.ExecContext(ctx,
		`INSERT INTO sessions(token, data, expiry) VALUES (?, ?, julianday(?))
		 ON CONFLICT(token) DO UPDATE SET data = excluded.data, expiry = excluded.expiry`,
		token, b, expiry.UTC().Format("2006-01-02 15:04:05.999"))
	return err
}

func (s *SQLiteStore) Delete(token string) error {
	return s.DeleteCtx(context.Background(), token)
}

func (s *SQLiteStore) DeleteCtx(ctx context.Context, token string) error {
	_, err := s.W.ExecContext(ctx, `DELETE FROM sessions WHERE token = ?`, token)
	return err
}

// Cleanup deletes expired sessions every interval until ctx is cancelled.
func (s *SQLiteStore) Cleanup(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			_, _ = s.W.ExecContext(ctx, `DELETE FROM sessions WHERE expiry < julianday('now')`)
		}
	}
}
