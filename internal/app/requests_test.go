package app

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/macklus/arrgo/internal/kit/auth"
	"github.com/macklus/arrgo/internal/store"
)

func login(t *testing.T, base, user, pw string) *webClient {
	t.Helper()
	jar, _ := cookiejar.New(nil)
	w := &webClient{t: t, base: base, c: &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	tok := w.csrf("/login")
	resp, err := w.c.PostForm(base+"/login", url.Values{"_csrf": {tok}, "username": {user}, "password": {pw}})
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.Header.Get("Location") != "/" {
		t.Fatalf("login %s failed", user)
	}
	return w
}

func (w *webClient) page(path string) string {
	w.t.Helper()
	resp, err := w.c.Get(w.base + path)
	if err != nil {
		w.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return string(b)
}

// Done-when of iteration 7: a user requests, the admin approves and it is downloaded.
func TestUserRequestApprovedAndDownloaded(t *testing.T) {
	cfg := testConfig(t)
	fakes := newFakes(t, cfg.DataDir)
	cfg.TMDB.URL, cfg.TMDB.APIKey = fakes.tmdb.URL, "k"
	cfg.Engine.TickSeconds, cfg.Engine.NotifyWindowSec = 1, 0
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a, err := New(ctx, cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), "test")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	for _, c := range []struct {
		table string
		comp  store.Component
	}{
		{store.TableSources, store.Component{Name: "jackett", Type: "torznab", Enabled: true, Interval: 3600, Config: map[string]string{"url": fakes.torznab.URL}}},
		{store.TableClients, store.Component{Name: "qbit", Type: "qbittorrent", Enabled: true, Config: map[string]string{"url": fakes.qbit.URL,
			"path_map": "/downloads=" + filepath.Join(cfg.DataDir, "downloads", "torrent")}}},
	} {
		a.Repo.SaveComponent(ctx, c.table, c.comp)
	}
	for _, u := range [][3]string{{"admin", "admin password", "admin"}, {"alice", "alice password", "user"}, {"vera", "vera password", "viewer"}} {
		h, _ := auth.HashPassword(u[1])
		a.Repo.CreateUser(ctx, u[0], h, u[2])
	}
	a.Start(ctx)
	srv := httptest.NewServer(a.Web)
	defer srv.Close()

	vera := login(t, srv.URL, "vera", "vera password")
	if code, _, _ := vera.post("/requests", url.Values{"kind": {"movie"}, "key": {"tmdb:329865"}}); code != http.StatusForbidden {
		t.Fatalf("a viewer cannot request: %d", code)
	}
	alice := login(t, srv.URL, "alice", "alice password")
	if p := alice.page("/requests/new?kind=movie&q=arrival"); !strings.Contains(p, "tmdb:329865") {
		t.Fatalf("lookup for users: %s", p)
	}
	alice.post("/requests", url.Values{"kind": {"movie"}, "key": {"tmdb:329865"}, "title": {"Arrival"}, "year": {"2016"}})
	if code, _, _ := alice.post("/requests", url.Values{"kind": {"movie"}, "key": {"tmdb:329865"}}); code != http.StatusSeeOther {
		t.Fatal("duplicate request should redirect with a message")
	}
	rs, _ := a.Repo.Requests(ctx, 0, "")
	if len(rs) != 1 || rs[0].Status != store.RequestPending || rs[0].Username != "alice" {
		t.Fatalf("requests %+v", rs)
	}
	if a.Repo.CountEntities(ctx, "movie") != 0 {
		t.Fatal("nothing is added before approval")
	}
	if code, _, _ := alice.post("/requests/"+itoa(rs[0].ID)+"/approve", url.Values{}); code != http.StatusForbidden {
		t.Fatal("users cannot approve")
	}
	admin := login(t, srv.URL, "admin", "admin password")
	if p := admin.page("/requests?status=pending"); !strings.Contains(p, "Arrival (2016)") || !strings.Contains(p, "Approve") {
		t.Fatalf("admin view: %s", p)
	}
	admin.post("/requests/"+itoa(rs[0].ID)+"/approve", url.Values{})
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if r, _ := a.Repo.Request(ctx, rs[0].ID); r.EntityID > 0 && a.Repo.HasFile(ctx, r.EntityID) {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if p := alice.page("/requests"); !strings.Contains(p, "available") {
		t.Fatalf("alice should see her request available: %s", p)
	}
	r, _ := a.Repo.Request(ctx, rs[0].ID)
	if r.Status != store.RequestAvailable || r.DecidedBy != "admin" {
		t.Fatalf("request %+v", r)
	}
	// Auto-approve skips the admin.
	alice2, _ := a.Repo.UserByName(ctx, "alice")
	a.Repo.SetAutoApprove(ctx, alice2.ID, true)
	alice.post("/requests", url.Values{"kind": {"movie"}, "title": {"Some Film"}, "year": {"2001"}})
	rs, _ = a.Repo.Requests(ctx, alice2.ID, store.RequestApproved)
	if len(rs) != 1 || rs[0].Title != "Some Film" {
		t.Fatalf("auto-approved %+v", rs)
	}
}
