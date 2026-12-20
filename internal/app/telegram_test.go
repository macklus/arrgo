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
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/macklus/arrgo/internal/core"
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
	fake.Creds = func() (int, string) {
		id, _ := strconv.Atoi(a.Repo.Setting(context.Background(), "telegram_api_id", ""))
		return id, a.Repo.Setting(context.Background(), "telegram_api_hash", "")
	}
	fake.AddChannel(telegram.Channel{ID: 777, AccessHash: 1, Title: "Friends' movies"}, "PrivAteHash1")
	fake.Post(777, "", "Paprika.2006.1080p.BluRay.x264-GRP.mkv", []byte("paprika movie bytes"))
	a.TG, a.Peers.API = fake, fake
	a.Start(ctx)

	srv := httptest.NewServer(a.Web)
	defer srv.Close()
	jar, _ := cookiejar.New(nil)
	w := &webClient{t: t, base: srv.URL, c: &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	w.setup()
	page := func() string {
		resp, err := w.c.Get(srv.URL + "/settings/telegram")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return string(b)
	}
	// Step 1: only the application credentials are asked for.
	if p := page(); !strings.Contains(p, `name="api_hash"`) || strings.Contains(p, `name="phone"`) {
		t.Fatalf("step 1: %s", p)
	}
	w.post("/settings/telegram/app", url.Values{"api_id": {"12345"}, "api_hash": {"abcdef"}})
	// Step 2: the account login, without the credentials.
	if p := page(); strings.Contains(p, `name="api_hash"`) || !strings.Contains(p, `name="phone"`) {
		t.Fatalf("step 2: %s", p)
	}
	// Other credentials can be entered before logging in.
	w.post("/settings/telegram/app/reset", url.Values{})
	if !strings.Contains(page(), `name="api_hash"`) {
		t.Fatal("reset did not ask for the credentials again")
	}
	w.post("/settings/telegram/app", url.Values{"api_id": {"12345"}, "api_hash": {"abcdef"}})
	// Account login from the web: phone → code → 2FA password.
	w.post("/settings/telegram/code", url.Values{"phone": {"+34 600 000 000"}})
	if !strings.Contains(page(), "A code was sent") {
		t.Fatal("code step")
	}
	w.post("/settings/telegram/signin", url.Values{"code": {"12345"}})
	if !strings.Contains(page(), "Two-step verification password") {
		t.Fatal("password step")
	}
	w.post("/settings/telegram/password", url.Values{"password": {"two-step"}})
	if p := page(); !strings.Contains(p, "Logged in as") || strings.Contains(p, `name="api_hash"`) || strings.Contains(p, `name="phone"`) {
		t.Fatalf("not logged in: %s", p)
	}
	// Private channel by invite link.
	w.post("/settings/sources", url.Values{"type": {"telegram"}, "name": {"friends"}, "enabled": {"on"}, "interval": {"3600"},
		"cfg_channel": {"https://t.me/+PrivAteHash1"}})
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && a.Index.CountBySource(ctx)[1] == 0 {
		time.Sleep(20 * time.Millisecond)
	}
	if a.Index.CountBySource(ctx)[1] != 1 {
		t.Fatal("the channel was not indexed")
	}
	// The Available page lists it, filtered by source and kind.
	get := func(path string) string {
		resp, err := w.c.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return string(b)
	}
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
	if p := get("/settings/sources"); !strings.Contains(p, "/settings/sources/1/loadall") || !strings.Contains(p, "can take a long time") {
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
	// Logging out goes back to step 1, with the api_id suggested again.
	w.post("/settings/telegram/logout", url.Values{})
	if p := page(); !strings.Contains(p, `name="api_hash"`) || !strings.Contains(p, `value="12345"`) || strings.Contains(p, "Logged in as") {
		t.Fatalf("after logout: %s", p)
	}
}
