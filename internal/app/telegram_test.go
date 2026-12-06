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
	"github.com/macklus/arrgo/internal/telegram"
)

// Done-when of iteration 5 with the fake Telegram API: a private channel is indexed and a
// movie is downloaded from it.
func TestPrivateTelegramChannel(t *testing.T) {
	cfg := testConfig(t)
	cfg.Engine.TickSeconds = 1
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
	a.TG, a.Peers.API = fake, fake
	a.Start(ctx)

	srv := httptest.NewServer(a.Web)
	defer srv.Close()
	jar, _ := cookiejar.New(nil)
	w := &webClient{t: t, base: srv.URL, c: &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	tok := w.csrf("/setup")
	resp, err := w.c.PostForm(srv.URL+"/setup", url.Values{"_csrf": {tok}, "username": {"admin"}, "password": {"admin password"}})
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	page := func() string {
		resp, err := w.c.Get(srv.URL + "/settings/telegram")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return string(b)
	}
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
	if !strings.Contains(page(), "Logged in as") {
		t.Fatalf("not logged in: %s", page())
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
}
