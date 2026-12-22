package app

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/store"
	"github.com/macklus/arrgo/internal/telegram"
)

// Done-when of iteration 5 with the fake Telegram API: a private channel is indexed and a
// movie is downloaded from it.
func TestPrivateTelegramChannel(t *testing.T) {
	cfg := testConfig(t)
	cfg.Engine.TickSeconds = 1
	cfg.Telegram.LiveUpdates = true
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a, err := New(ctx, cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), "test")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	fake := telegram.NewFake()
	fake.Password2FA = "two-step"
	fake.AddChannel(telegram.Channel{ID: 777, AccessHash: 1, Title: "Friends' movies"}, "PrivAteHash1")
	fake.Post(777, "", "Paprika.2006.1080p.BluRay.x264-GRP.mkv", []byte("paprika movie bytes"))
	// Account 1 is the fake with the channel; other accounts are empty fakes.
	a.Telegram.New = func(acc telegram.Account) telegram.API {
		f := fake
		if acc.ID != 1 {
			f = telegram.NewFake()
		}
		f.Creds = func() (int, string) { return acc.APIID, acc.APIHash }
		return f
	}
	a.Start(ctx)

	srv := httptest.NewServer(a.Web)
	defer srv.Close()
	jar, _ := cookiejar.New(nil)
	w := &webClient{t: t, base: srv.URL, c: &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	w.setup()
	get := func(path string) string {
		resp, err := w.c.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return string(b)
	}
	const tgPage, account1 = "/settings/sources/telegram", "/settings/sources/telegram/accounts/1"
	// Without an account, a channel cannot be added.
	if p := get(tgPage); !strings.Contains(p, "No account yet") || !strings.Contains(p, `disabled title="Add an account first"`) {
		t.Fatalf("no accounts: %s", p)
	}
	if _, loc, _ := w.get("/settings/sources/new?type=telegram"); loc != tgPage {
		t.Fatalf("new channel without an account goes to %q", loc)
	}
	// The old settings page moved.
	if _, loc, _ := w.get("/settings/telegram"); loc != tgPage {
		t.Fatalf("old page redirects to %q", loc)
	}
	// An account needs its application when config.yaml has none.
	if code, _, body := w.post("/settings/sources/telegram/accounts", url.Values{"name": {"Personal"}, "phone": {"+34 600 000 000"}}); code != http.StatusUnprocessableEntity || !strings.Contains(body, "api_id") {
		t.Fatalf("account without application: %d %s", code, body)
	}
	// Account login from the web: application and phone → code → 2FA password.
	if _, loc, _ := w.post("/settings/sources/telegram/accounts", url.Values{"name": {"Personal"}, "phone": {"+34 600 000 000"},
		"api_id": {"12345"}, "api_hash": {"abcdef"}}); loc != account1 {
		t.Fatalf("new account goes to %q", loc)
	}
	if p := get(account1); !strings.Contains(p, "Telegram sent a code") || !strings.Contains(p, `name="code"`) {
		t.Fatalf("code step: %s", p)
	}
	w.post(account1+"/signin", url.Values{"code": {"12345"}})
	if !strings.Contains(get(account1), "Two-step verification password") {
		t.Fatal("password step")
	}
	w.post(account1+"/password", url.Values{"password": {"two-step"}})
	if p := get(account1); !strings.Contains(p, "Logged in") || !strings.Contains(p, "Test User") || strings.Contains(p, `name="api_hash"`) {
		t.Fatalf("not logged in: %s", p)
	}
	if p := get(tgPage); !strings.Contains(p, "Personal") || !strings.Contains(p, "Logged in") || !strings.Contains(p, `href="/settings/sources/new?type=telegram"`) {
		t.Fatalf("accounts table: %s", p)
	}
	// A second account, logged out: it is offered for channels too.
	w.post("/settings/sources/telegram/accounts", url.Values{"name": {"Work"}, "phone": {"+34 611 111 111"}, "api_id": {"12345"}, "api_hash": {"abcdef"}})
	if p := get("/settings/sources/new?type=telegram&account=2"); !strings.Contains(p, `<option value="2" selected>Work</option>`) || !strings.Contains(p, `<option value="1">Personal</option>`) {
		t.Fatalf("account choice: %s", p)
	}
	// A channel must name an existing account.
	if code, _, _ := w.post("/settings/sources", url.Values{"type": {"telegram"}, "name": {"bad"}, "enabled": {"on"}, "interval": {"120"},
		"cfg_channel": {"https://t.me/+PrivAteHash1"}, "cfg_account": {"9"}}); code != http.StatusUnprocessableEntity {
		t.Fatalf("unknown account: %d", code)
	}
	// Private channel by invite link.
	w.post("/settings/sources", url.Values{"type": {"telegram"}, "name": {"friends"}, "enabled": {"on"}, "interval": {"3600"},
		"cfg_channel": {"https://t.me/+PrivAteHash1"}, "cfg_account": {"1"}})
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && a.Index.CountBySource(ctx)[1] == 0 {
		time.Sleep(20 * time.Millisecond)
	}
	if a.Index.CountBySource(ctx)[1] != 1 {
		t.Fatal("the channel was not indexed")
	}
	// The Available page lists it, filtered by source and kind.
	if p := get("/available?source=1"); !strings.Contains(p, "Paprika.2006.1080p.BluRay.x264-GRP") || !strings.Contains(p, "friends (1)") {
		t.Fatalf("available: %s", p)
	}
	if p := get("/available?kind=tv"); strings.Contains(p, "Paprika.2006") {
		t.Fatal("the kind filter does not filter")
	}
	if p := get("/available?q=paprika"); !strings.Contains(p, "Paprika (2006)") {
		t.Fatalf("title filter: %s", p)
	}
	if p := get("/available?source=99"); strings.Contains(p, "Paprika.2006") {
		t.Fatal("the source filter does not filter")
	}
	if p := get("/available?quality=Bluray-1080p&codec=x264"); !strings.Contains(p, "Paprika.2006") || !strings.Contains(p, `<option value="Bluray-1080p" selected>`) {
		t.Fatalf("column filters: %s", p)
	}
	if p := get("/available?codec=-"); strings.Contains(p, "Paprika.2006") {
		t.Fatal("codec None lists an x264 release")
	}
	// The Items cell of the sources page, reloaded by htmx while the source polls.
	if resp, err := w.c.Get(srv.URL + "/settings/sources/1/items"); err != nil {
		t.Fatal(err)
	} else {
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if !strings.Contains(string(b), `id="items-1"`) || !strings.Contains(string(b), ">1") {
			t.Fatalf("items cell: %s", b)
		}
	}
	id, err := a.Engine.Add(ctx, core.Entity{Kind: core.KindMovie, Title: "Paprika", Year: 2006, Monitored: true}, true)
	if err != nil {
		t.Fatal(err)
	}
	deadline = time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) && !a.Repo.HasFile(ctx, id) {
		time.Sleep(50 * time.Millisecond)
	}
	file := filepath.Join(cfg.DataDir, "media", "movies", "Paprika (2006)", "Paprika (2006) [Bluray-1080p].mkv")
	b, err := os.ReadFile(file)
	if err != nil || string(b) != "paprika movie bytes" {
		t.Fatalf("imported file: %q %v", b, err)
	}
	// A new post arrives as a push update and is indexed without waiting for the interval.
	fake.Post(777, "", "Perfect.Blue.1997.1080p.BluRay-GRP.mkv", []byte("pb"))
	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && a.Index.CountBySource(ctx)[1] < 2 {
		time.Sleep(20 * time.Millisecond)
	}
	if a.Index.CountBySource(ctx)[1] != 2 {
		t.Fatal("push update did not trigger a poll")
	}
	// Load all re-reads the whole history from the first message.
	if p := get(tgPage); !strings.Contains(p, "/settings/sources/1/loadall") || !strings.Contains(p, "can take a long time") {
		t.Fatalf("no Load all: %s", p)
	}
	w.post("/settings/sources/1/loadall", url.Values{})
	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if st := a.Indexer.Statuses(); len(st) == 1 && !st[0].Loading && st[0].Loaded > 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if st := a.Indexer.Statuses(); st[0].Loading || st[0].Loaded != 2 {
		t.Fatalf("load all: %+v", st[0])
	}
	// The channel shows its account; an account with channels cannot be deleted.
	if p := get(tgPage); !strings.Contains(p, "friends") || !strings.Contains(p, `data-label="Account">Personal`) {
		t.Fatalf("channels table: %s", p)
	}
	if _, _, _ = w.post(account1+"/delete", url.Values{}); !strings.Contains(get(account1), "still reads 1 channels") {
		t.Fatal("an account with channels was deleted")
	}
	// An account without channels is deleted.
	if _, loc, _ := w.post("/settings/sources/telegram/accounts/2/delete", url.Values{}); loc != tgPage {
		t.Fatalf("delete goes to %q", loc)
	}
	if accs, _ := a.Repo.TelegramAccounts(ctx); len(accs) != 1 {
		t.Fatalf("accounts after delete: %+v", accs)
	}
	// Logging out keeps the account, which asks for the phone again.
	w.post(account1+"/logout", url.Values{})
	if p := get(account1); !strings.Contains(p, `name="phone"`) || !strings.Contains(p, `value="+34600000000"`) || strings.Contains(p, "Test User") {
		t.Fatalf("after logout: %s", p)
	}
}

// An instance that logged in before arrgo had several accounts (credentials in config.yaml,
// main.session) keeps its account and its channels after the upgrade.
func TestTelegramSessionOfEarlierVersions(t *testing.T) {
	ctx := context.Background()
	cfg := testConfig(t)
	cfg.Telegram.APIID, cfg.Telegram.APIHash = 99, "fromconfig"
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	a, err := New(ctx, cfg, log, "test")
	if err != nil {
		t.Fatal(err)
	}
	if accs, _ := a.Repo.TelegramAccounts(ctx); len(accs) != 0 {
		t.Fatalf("an account without a session: %+v", accs)
	}
	id, _ := a.Repo.SaveComponent(ctx, "sources", store.Component{Name: "old", Type: "telegram", Enabled: true, Interval: 7200,
		Config: map[string]string{"channel": "@films"}})
	a.Close()
	if err := os.MkdirAll(filepath.Join(cfg.ConfigDir, "telegram"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfg.ConfigDir, "telegram", "main.session"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	a, err = New(ctx, cfg, log, "test")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	accs, _ := a.Repo.TelegramAccounts(ctx)
	if len(accs) != 1 || accs[0].Session != "main.session" || accs[0].APIHash != "" {
		t.Fatalf("adopted account %+v", accs)
	}
	if c, _ := a.Repo.Component(ctx, "sources", id); c.Get("account") != "1" {
		t.Fatalf("the old channel has no account: %v", c.Config)
	}
	if api, err := a.Telegram.API(ctx, 1); err != nil || !api.Configured() {
		t.Fatal("the account does not use the application of config.yaml")
	}
}
