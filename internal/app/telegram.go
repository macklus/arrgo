package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/macklus/arrgo/internal/store"
	"github.com/macklus/arrgo/internal/telegram"
)

// telegramAccounts lists the accounts for telegram.Accounts.
func (a *App) telegramAccounts(ctx context.Context) ([]telegram.Account, error) {
	rows, err := a.Repo.TelegramAccounts(ctx)
	out := make([]telegram.Account, 0, len(rows))
	for _, r := range rows {
		out = append(out, telegram.Account{ID: r.ID, Name: r.Name, Phone: r.Phone, APIID: r.APIID, APIHash: r.APIHash, Session: r.Session})
	}
	return out, err
}

// adoptTelegramSession keeps the account of versions with a single account: its session
// (main.session, credentials in config.yaml) becomes account 1, and Telegram sources without
// an account are given the default one.
func (a *App) adoptTelegramSession(ctx context.Context) error {
	accs, err := a.Repo.TelegramAccounts(ctx)
	if err != nil {
		return err
	}
	if len(accs) == 0 {
		if _, err := os.Stat(filepath.Join(a.Cfg.ConfigDir, "telegram", "main.session")); err != nil {
			return nil
		}
		if _, err := a.Repo.SaveTelegramAccount(ctx, store.TelegramAccount{Name: "Telegram", Session: "main.session"}); err != nil {
			return err
		}
		if accs, err = a.Repo.TelegramAccounts(ctx); err != nil || len(accs) == 0 {
			return err
		}
	}
	comps, err := a.Repo.Components(ctx, store.TableSources)
	if err != nil {
		return err
	}
	for _, c := range comps {
		if c.Type != "telegram" || c.Get("account") != "" {
			continue
		}
		c.Config["account"] = strconv.FormatInt(accs[0].ID, 10)
		if _, err := a.Repo.SaveComponent(ctx, store.TableSources, c); err != nil {
			return err
		}
	}
	return nil
}

// telegramHealth reports the accounts that read enabled channels: needed is false when no
// Telegram channel is enabled.
func (a *App) telegramHealth(ctx context.Context) (needed bool, account string, err error) {
	comps, _ := a.Repo.Components(ctx, store.TableSources)
	used := map[int64]bool{}
	for _, c := range comps {
		if c.Type == "telegram" && c.Enabled {
			needed = true
			id := int64(c.Int("account", 0))
			if acc, ok := a.Telegram.Account(ctx, id); ok {
				id = acc.ID
			}
			used[id] = true
		}
	}
	if !needed {
		return false, "", nil
	}
	var names []string
	var errs []error
	for id := range used {
		acc, ok := a.Telegram.Account(ctx, id)
		if !ok || id == 0 {
			errs = append(errs, telegram.ErrNoAccount)
			continue
		}
		name, err := a.Telegram.ForAccount(id).API.Self(ctx)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", acc.Name, err))
			continue
		}
		names = append(names, name)
	}
	return true, strings.Join(names, ", "), errors.Join(errs...)
}
