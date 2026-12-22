package store

import (
	"context"
	"path/filepath"
	"testing"
)

// The single account of earlier versions (credentials entered from the web) becomes
// account 1, with the session it always had.
func TestTelegramAccountsMigration(t *testing.T) {
	ctx := context.Background()
	db, err := OpenMigrated(ctx, filepath.Join(t.TempDir(), "app.db"), "app")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	// Back to before the migration, with the old settings.
	for _, q := range []string{`DROP TABLE telegram_accounts`, `DELETE FROM schema_migrations WHERE version = '0012_telegram_accounts.sql'`,
		`INSERT INTO settings(key, value) VALUES ('telegram_api_id', '4242'), ('telegram_api_hash', 'cafe')`} {
		if _, err := db.W.ExecContext(ctx, q); err != nil {
			t.Fatal(q, err)
		}
	}
	if err := Migrate(ctx, db.W, "app"); err != nil {
		t.Fatal(err)
	}
	a := App{DB: db}
	accs, err := a.TelegramAccounts(ctx)
	if err != nil || len(accs) != 1 {
		t.Fatalf("accounts %+v %v", accs, err)
	}
	if got := accs[0]; got.ID != 1 || got.APIID != 4242 || got.APIHash != "cafe" || got.Session != "main.session" {
		t.Fatalf("migrated account %+v", got)
	}
	if a.Setting(ctx, "telegram_api_hash", "") != "" {
		t.Fatal("the old api_hash setting is left behind")
	}
	// New accounts get their own session file and never reuse an id.
	id, err := a.SaveTelegramAccount(ctx, TelegramAccount{Name: "Work", Phone: "+34600"})
	if err != nil || id != 2 {
		t.Fatalf("new account %d %v", id, err)
	}
	if got, _ := a.TelegramAccount(ctx, 2); got.Session != "account-2.session" {
		t.Fatalf("session %q", got.Session)
	}
	if _, err := a.SaveTelegramAccount(ctx, TelegramAccount{Name: "Work"}); err == nil {
		t.Fatal("two accounts with one name")
	}
	if err := a.DeleteTelegramAccount(ctx, 2); err != nil {
		t.Fatal(err)
	}
	if id, _ := a.SaveTelegramAccount(ctx, TelegramAccount{Name: "Again"}); id != 3 {
		t.Fatalf("id reused: %d", id)
	}
}
