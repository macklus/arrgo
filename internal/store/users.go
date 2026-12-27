package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/macklus/arrgo/internal/core"
)

// User is a row of users.
type User struct {
	ID          int64
	Username    string
	Role        string
	Disabled    bool
	AutoApprove bool
	CreatedAt   time.Time
	LastLoginAt time.Time
	hash        string
}

// PasswordHash returns the stored argon2id hash.
func (u User) PasswordHash() string { return u.hash }

// App is the repository over app.db.
type App struct{ *DB }

// CountUsers returns how many users exist.
func (a App) CountUsers(ctx context.Context) (int, error) {
	var n int
	err := a.R.QueryRowContext(ctx, `SELECT count(*) FROM users`).Scan(&n)
	return n, err
}

// CreateUser inserts a user and returns its id.
func (a App) CreateUser(ctx context.Context, username, hash, role string) (int64, error) {
	res, err := a.W.ExecContext(ctx, `INSERT INTO users(username, password_hash, role) VALUES (?, ?, ?)`, username, hash, role)
	if err != nil {
		return 0, fmt.Errorf("create user %s: %w", username, err)
	}
	return res.LastInsertId()
}

// CreateFirstAdmin creates the admin only if there are no users yet, atomically.
func (a App) CreateFirstAdmin(ctx context.Context, username, hash string) (int64, error) {
	res, err := a.W.ExecContext(ctx, `INSERT INTO users(username, password_hash, role)
		SELECT ?, ?, 'admin' WHERE NOT EXISTS (SELECT 1 FROM users)`, username, hash)
	if err != nil {
		return 0, fmt.Errorf("create admin: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return 0, errors.New("users already exist")
	}
	return res.LastInsertId()
}

const userCols = `id, username, password_hash, role, disabled, created_at, coalesce(last_login_at, 0), auto_approve`

func scanUser(sc interface{ Scan(...any) error }) (User, error) {
	var u User
	var created, last int64
	err := sc.Scan(&u.ID, &u.Username, &u.hash, &u.Role, &u.Disabled, &created, &last, &u.AutoApprove)
	u.CreatedAt = time.Unix(created, 0)
	if last > 0 {
		u.LastLoginAt = time.Unix(last, 0)
	}
	return u, err
}

// UserByName finds a user by name (case insensitive).
func (a App) UserByName(ctx context.Context, name string) (User, error) {
	u, err := scanUser(a.R.QueryRowContext(ctx, `SELECT `+userCols+` FROM users WHERE username = ?`, name))
	if errors.Is(err, sql.ErrNoRows) {
		return u, core.ErrNotFound
	}
	return u, err
}

// UserByID finds a user by id.
func (a App) UserByID(ctx context.Context, id int64) (User, error) {
	u, err := scanUser(a.R.QueryRowContext(ctx, `SELECT `+userCols+` FROM users WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return u, core.ErrNotFound
	}
	return u, err
}

// Users lists every user by name.
func (a App) Users(ctx context.Context) ([]User, error) {
	rows, err := a.R.QueryContext(ctx, `SELECT `+userCols+` FROM users ORDER BY username`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []User
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// UpdateUser changes role and disabled flag.
func (a App) UpdateUser(ctx context.Context, id int64, role string, disabled bool) error {
	_, err := a.W.ExecContext(ctx, `UPDATE users SET role = ?, disabled = ? WHERE id = ?`, role, disabled, id)
	return err
}

// SetPassword replaces the password hash.
func (a App) SetPassword(ctx context.Context, id int64, hash string) error {
	_, err := a.W.ExecContext(ctx, `UPDATE users SET password_hash = ? WHERE id = ?`, hash, id)
	return err
}

// DeleteUser removes a user with its tokens and requests. Its sessions become useless
// because the session middleware reloads the user on every request.
func (a App) DeleteUser(ctx context.Context, id int64) error {
	return a.Tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM media_requests WHERE user_id = ?`, id); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `DELETE FROM users WHERE id = ?`, id)
		return err
	})
}

// CountAdmins returns the number of enabled admins.
func (a App) CountAdmins(ctx context.Context) (int, error) {
	var n int
	err := a.R.QueryRowContext(ctx, `SELECT count(*) FROM users WHERE role = 'admin' AND disabled = 0`).Scan(&n)
	return n, err
}

// TouchLogin records a successful login.
func (a App) TouchLogin(ctx context.Context, id int64) error {
	_, err := a.W.ExecContext(ctx, `UPDATE users SET last_login_at = unixepoch() WHERE id = ?`, id)
	return err
}

// APIToken is a row of api_tokens (never the token itself).
type APIToken struct {
	ID         int64
	UserID     int64
	Name       string
	CreatedAt  time.Time
	LastUsedAt time.Time
}

// CreateToken stores the hash of a new API token.
func (a App) CreateToken(ctx context.Context, userID int64, name, hash string) (int64, error) {
	res, err := a.W.ExecContext(ctx, `INSERT INTO api_tokens(user_id, name, token_hash) VALUES (?, ?, ?)`, userID, name, hash)
	if err != nil {
		return 0, fmt.Errorf("create token: %w", err)
	}
	return res.LastInsertId()
}

// Tokens lists the tokens of a user.
func (a App) Tokens(ctx context.Context, userID int64) ([]APIToken, error) {
	rows, err := a.R.QueryContext(ctx, `SELECT id, user_id, name, created_at, coalesce(last_used_at, 0)
		FROM api_tokens WHERE user_id = ? ORDER BY id`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []APIToken
	for rows.Next() {
		var t APIToken
		var c, l int64
		if err := rows.Scan(&t.ID, &t.UserID, &t.Name, &c, &l); err != nil {
			return nil, err
		}
		t.CreatedAt = time.Unix(c, 0)
		if l > 0 {
			t.LastUsedAt = time.Unix(l, 0)
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// DeleteTokens removes every token of a user.
func (a App) DeleteTokens(ctx context.Context, userID int64) error {
	_, err := a.W.ExecContext(ctx, `DELETE FROM api_tokens WHERE user_id = ?`, userID)
	return err
}

// DeleteToken removes a token owned by userID.
func (a App) DeleteToken(ctx context.Context, userID, id int64) error {
	_, err := a.W.ExecContext(ctx, `DELETE FROM api_tokens WHERE id = ? AND user_id = ?`, id, userID)
	return err
}

// UserByTokenHash resolves an API token hash to its enabled user and marks it used.
func (a App) UserByTokenHash(ctx context.Context, hash string) (User, error) {
	u, err := scanUser(a.R.QueryRowContext(ctx, `SELECT `+userColsU+`
		FROM api_tokens t JOIN users u ON u.id = t.user_id WHERE t.token_hash = ? AND u.disabled = 0`, hash))
	if errors.Is(err, sql.ErrNoRows) {
		return u, core.ErrNotFound
	}
	if err != nil {
		return u, err
	}
	_, _ = a.W.ExecContext(ctx, `UPDATE api_tokens SET last_used_at = unixepoch() WHERE token_hash = ?`, hash)
	return u, nil
}

const userColsU = `u.id, u.username, u.password_hash, u.role, u.disabled, u.created_at, coalesce(u.last_login_at, 0), u.auto_approve`

// AdminUser returns the administrator (arrgo has a single one).
func (a App) AdminUser(ctx context.Context) (User, error) {
	u, err := scanUser(a.R.QueryRowContext(ctx, `SELECT `+userCols+` FROM users WHERE role = 'admin' ORDER BY id LIMIT 1`))
	if errors.Is(err, sql.ErrNoRows) {
		return u, core.ErrNotFound
	}
	return u, err
}

// CreateAdmin creates the administrator when there is none yet.
func (a App) CreateAdmin(ctx context.Context, username, hash string) (int64, error) {
	res, err := a.W.ExecContext(ctx, `INSERT INTO users(username, password_hash, role)
		SELECT ?, ?, 'admin' WHERE NOT EXISTS (SELECT 1 FROM users WHERE role = 'admin')`, username, hash)
	if err != nil {
		return 0, fmt.Errorf("create admin: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return 0, errors.New("an administrator exists already")
	}
	return res.LastInsertId()
}
