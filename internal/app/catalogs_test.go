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

	"github.com/macklus/arrgo/internal/core"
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

// Setup step 3: the catalogs ticked are enabled and their first indexing starts; the TMDB
// catalog asks for the user's own key.
func TestSetupCatalogs(t *testing.T) {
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
	tok := w.csrf("/setup")
	for _, step := range []struct {
		path string
		form url.Values
	}{
		{"/setup", url.Values{"username": {"admin"}}}, // open access
		{"/setup/language", url.Values{"language": {""}, "force_language": {"new"}}},
	} {
		step.form.Set("_csrf", tok)
		resp, err := w.c.PostForm(srv.URL+step.path, step.form)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
	}
	resp, err := w.c.Get(srv.URL + "/setup/catalogs")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	page := string(b)
	if resp.StatusCode != http.StatusOK || !strings.Contains(page, "Step 3 of 4") || !strings.Contains(page, `name="cat_imdb" checked`) ||
		strings.Contains(page, `name="cat_openlibrary" checked`) || !strings.Contains(page, `name="tmdb_api_key"`) {
		t.Fatalf("catalogs step: %d %s", resp.StatusCode, page)
	}
	post := func(form url.Values) (*http.Response, string) {
		form.Set("_csrf", tok)
		resp, err := w.c.PostForm(srv.URL+"/setup/catalogs", form)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp, string(b)
	}
	if resp, body := post(url.Values{"cat_tmdb": {"on"}}); resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(body, "needs your own TMDB key") {
		t.Fatalf("tmdb without a key: %d", resp.StatusCode)
	}
	if a.CatalogEnabled("tmdb") {
		t.Fatal("a refused step saved the catalogs")
	}
	if resp, _ := post(url.Values{"cat_imdb": {"on"}, "opt_imdb_min_votes": {"1"}}); resp.Header.Get("Location") != "/setup/library" {
		t.Fatalf("catalogs → %d %q", resp.StatusCode, resp.Header.Get("Location"))
	}
	if !a.CatalogEnabled("imdb") || a.CatalogEnabled("musicbrainz") || a.Repo.Setting(ctx, "catalog.imdb.min_votes", "") != "1" {
		t.Fatal("catalog choices not stored")
	}
	deadline := time.Now().Add(10 * time.Second)
	for a.MetaDBs["imdb"].State(ctx, "last_sync") == "" && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if c := a.MetaDBs["imdb"].Count(ctx); c["movie"] == 0 {
		t.Fatalf("first indexing did not run: %v", c)
	}
}

// The library scan waits while a catalog of the same kind runs its first indexing.
func TestScanWaitsForCatalogs(t *testing.T) {
	cfg := testConfig(t)
	ctx := context.Background()
	a, err := New(ctx, cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), "test")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	old := catalogWaitEvery
	catalogWaitEvery = 10 * time.Millisecond
	defer func() { catalogWaitEvery = old }()

	a.catalogs.running = map[string]time.Time{"imdb": time.Now()}
	if !a.CatalogFirstIndexing(core.KindMovie) || !a.CatalogFirstIndexing(core.KindTV) || a.CatalogFirstIndexing(core.KindMusic) {
		t.Fatal("first indexing of IMDb should hold movies and TV only")
	}
	done := make(chan bool)
	go func() { done <- a.waitCatalogs(ctx, core.KindMovie) }()
	select {
	case <-done:
		t.Fatal("did not wait")
	case <-time.After(50 * time.Millisecond):
	}
	// A scan while IMDb indexes skips the movie folder; it is scanned when the indexing ends.
	writeFile(t, filepath.Join(cfg.DataDir, "media", "movies", "Heat (1995)", "Heat (1995) [Bluray-1080p].mkv"), 100)
	a.Scanner.ScanAll(ctx)
	if n := a.Repo.CountEntities(ctx, core.KindMovie); n != 0 {
		t.Fatalf("held folder scanned: %d movies", n)
	}
	a.catalogs.mu.Lock()
	delete(a.catalogs.running, "imdb")
	a.catalogs.mu.Unlock()
	if !<-done {
		t.Fatal("wait failed")
	}
	a.Scanner.ScanPostponed(ctx)
	if n := a.Repo.CountEntities(ctx, core.KindMovie); n != 1 {
		t.Fatalf("postponed scan: %d movies", n)
	}
	// An update of an indexed catalog does not hold anything.
	if err := a.MetaDBs["imdb"].SetState(ctx, "last_sync", "1"); err != nil {
		t.Fatal(err)
	}
	a.catalogs.running = map[string]time.Time{"imdb": time.Now()}
	if a.CatalogFirstIndexing(core.KindMovie) {
		t.Fatal("an update held the scan")
	}
}
