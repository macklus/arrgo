package web

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// SQLiteStore implementa scs.Store y scs.CtxStore sobre la tabla sessions de app.db.
// El sqlite3store oficial de scs usa mattn (cgo); este usa database/sql con modernc.
type SQLiteStore struct {
	W *sql.DB // escritura (1 conexión)
	R *sql.DB // lectura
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

// Cleanup borra sesiones caducadas cada intervalo hasta que se cancele ctx.
func (s *SQLiteStore) Cleanup(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.W.ExecContext(ctx, `DELETE FROM sessions WHERE expiry < julianday('now')`)
		}
	}
}
