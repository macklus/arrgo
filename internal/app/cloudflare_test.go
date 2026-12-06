package app

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/macklus/arrgo/internal/store"
)

// Done-when of iteration 4 (second half): an indexer behind Cloudflare responds.
func TestCloudflareIndexerResponds(t *testing.T) {
	solves := 0
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if c, err := r.Cookie("cf_clearance"); err == nil && c.Value == "pass" {
			if r.URL.Query().Get("t") == "caps" {
				io.WriteString(w, `<caps><searching><search available="yes"/></searching></caps>`)
				return
			}
			io.WriteString(w, `<rss><channel><item><title>Cf.Movie.2020.1080p.WEB-DL-GRP</title><guid>cf1</guid>
				<torznab:attr name="magneturl" value="magnet:?xt=urn:btih:cccc"/></item></channel></rss>`)
			return
		}
		w.Header().Set("Server", "cloudflare")
		w.WriteHeader(403)
		io.WriteString(w, "<title>Just a moment...</title>")
	}))
	defer site.Close()
	solver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		solves++
		json.NewEncoder(w).Encode(map[string]any{"status": "ok", "solution": map[string]any{"status": 200, "response": "<html/>",
			"userAgent": "Mozilla/5.0 test", "cookies": []map[string]string{{"name": "cf_clearance", "value": "pass"}}}})
	}))
	defer solver.Close()

	cfg := testConfig(t)
	cfg.Solver.URL = solver.URL
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a, err := New(ctx, cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), "test")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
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

	form := url.Values{"type": {"torznab"}, "name": {"behind-cf"}, "enabled": {"on"}, "interval": {"3600"}, "cfg_url": {site.URL}}
	form.Set("action", "test")
	if _, _, body := w.post("/settings/sources", form); !strings.Contains(body, "Test passed") {
		t.Fatalf("test button: %s", body)
	}
	form.Del("action")
	w.post("/settings/sources", form)
	deadline := time.Now().Add(5 * time.Second)
	var n int
	for time.Now().Before(deadline) {
		n = a.Index.CountBySource(ctx)[1]
		if n > 0 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if n != 1 {
		t.Fatalf("items indexed through the solver: %d", n)
	}
	if solves != 1 {
		t.Fatalf("the clearance should be reused, solver ran %d times", solves)
	}
	if s, ok := a.Cache.FetchSession(ctx, "127.0.0.1"); !ok || s.UserAgent != "Mozilla/5.0 test" {
		t.Fatalf("session not stored in cache.db: %+v", s)
	}
	_ = store.TableSources
}
