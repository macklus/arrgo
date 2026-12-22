package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/macklus/arrgo/internal/core"
)

// TelegramAccount is a Telegram user account that reads channels.
type TelegramAccount struct {
	ID      int64
	Name    string
	Phone   string
	APIID   int
	APIHash string
	Session string // file name in /config/telegram
}

const tgAccountCols = `id, name, phone, api_id, api_hash, session`

func scanTGAccount(sc interface{ Scan(...any) error }) (TelegramAccount, error) {
	var t TelegramAccount
	err := sc.Scan(&t.ID, &t.Name, &t.Phone, &t.APIID, &t.APIHash, &t.Session)
	return t, err
}

// TelegramAccounts lists the accounts, oldest first (the first one is the default).
func (a App) TelegramAccounts(ctx context.Context) ([]TelegramAccount, error) {
	rows, err := a.R.QueryContext(ctx, `SELECT `+tgAccountCols+` FROM telegram_accounts ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TelegramAccount
	for rows.Next() {
		t, err := scanTGAccount(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// TelegramAccount returns one account.
func (a App) TelegramAccount(ctx context.Context, id int64) (TelegramAccount, error) {
	t, err := scanTGAccount(a.R.QueryRowContext(ctx, `SELECT `+tgAccountCols+` FROM telegram_accounts WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return t, fmt.Errorf("telegram account %d: %w", id, core.ErrNotFound)
	}
	return t, err
}

// SaveTelegramAccount inserts (ID 0) or updates an account. A new account gets the session
// file account-<id>.session unless one is given.
func (a App) SaveTelegramAccount(ctx context.Context, t TelegramAccount) (int64, error) {
	if t.ID > 0 {
		_, err := a.W.ExecContext(ctx, `UPDATE telegram_accounts SET name = ?, phone = ?, api_id = ?, api_hash = ? WHERE id = ?`,
			t.Name, t.Phone, t.APIID, t.APIHash, t.ID)
		return t.ID, err
	}
	var id int64
	err := a.Tx(ctx, func(tx *sql.Tx) error {
		session := t.Session
		if session == "" {
			session = fmt.Sprintf("pending-%s.session", t.Name)
		}
		res, err := tx.ExecContext(ctx, `INSERT INTO telegram_accounts (name, phone, api_id, api_hash, session) VALUES (?, ?, ?, ?, ?)`,
			t.Name, t.Phone, t.APIID, t.APIHash, session)
		if err != nil {
			return err
		}
		if id, err = res.LastInsertId(); err != nil {
			return err
		}
		if t.Session == "" {
			_, err = tx.ExecContext(ctx, `UPDATE telegram_accounts SET session = ? WHERE id = ?`, fmt.Sprintf("account-%d.session", id), id)
		}
		return err
	})
	return id, err
}

// DeleteTelegramAccount removes an account row.
func (a App) DeleteTelegramAccount(ctx context.Context, id int64) error {
	_, err := a.W.ExecContext(ctx, `DELETE FROM telegram_accounts WHERE id = ?`, id)
	return err
}
