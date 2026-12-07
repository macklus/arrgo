package app

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/macklus/arrgo/internal/metanode/metanodetest"
)

// Settings → Connectors → Media providers: enable the IMDb catalog, start its first
// indexing, see it indexed; the shared TMDB key is only used with a catalog enabled.
func TestLocalCatalogFirstIndexing(t *testing.T) {
	old := DefaultTMDBKey
	DefaultTMDBKey = "shared"
	defer func() { DefaultTMDBKey = old }()
	dumps := metanodetest.New(t)
	cfg := testConfig(t)
	cfg.TMDB.APIKey = ""
	cfg.Metanode.IMDb.DatasetURL, cfg.Metanode.IMDb.WikidataURL = dumps.URL+"/imdb", dumps.URL+"/sparql"
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a, err := New(ctx, cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), "test")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	a.ctx = ctx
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
	if p := get("/settings/providers"); !strings.Contains(p, "No TMDB key in use") || strings.Contains(p, "/settings/providers/imdb/start") {
		t.Fatalf("before: %s", p)
	}
	// Starting a catalog that is off is refused.
	if err := a.StartCatalog("imdb"); err == nil {
		t.Fatal("a disabled catalog started")
	}
	w.post("/settings/providers/imdb", url.Values{"enabled": {"on"}, "opt_min_votes": {"1"}})
	if p := get("/settings/providers"); !strings.Contains(p, "/settings/providers/imdb/start") || !strings.Contains(p, "shared TMDB key") {
		t.Fatalf("enabled: %s", p)
	}
	w.post("/settings/providers/imdb/start", url.Values{})
	deadline := time.Now().Add(10 * time.Second)
	var info string
	for time.Now().Before(deadline) {
		info = get("/settings/providers/imdb/status")
		if strings.Contains(info, "Indexed") {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !strings.Contains(info, "Indexed") || !strings.Contains(info, "Update now") {
		t.Fatalf("status: %s", info)
	}
	// The catalog resolves titles locally.
	if c := a.MetaDBs["imdb"].Count(ctx); c["movie"] == 0 || c["tv"] == 0 {
		t.Fatalf("imdb catalog %v", c)
	}
	// The TMDB catalog downloads one title per API call: never with the shared key.
	w.post("/settings/providers/tmdb", url.Values{"enabled": {"on"}})
	if err := a.StartCatalog("tmdb"); err == nil || !strings.Contains(err.Error(), "own TMDB key") {
		t.Fatalf("tmdb catalog with the shared key: %v", err)
	}
}
