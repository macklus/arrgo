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

	"github.com/macklus/arrgo/internal/catalog/metanode/metanodetest"
	"github.com/macklus/arrgo/internal/core"
)

// Settings → Metadata providers: four tiles, amber until connected; IMDb is
// connected from its panel in one step and indexed; the shared TMDB key is only used with a
// catalog connected; Disconnect turns the catalog off.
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
	p := get("/settings/providers")
	if n := tileCatalogs() + len(liveDefs); strings.Count(p, `class="ptile off"`) != n || strings.Count(p, "Click to connect") != n || strings.Contains(p, `id="provider-panel"`) {
		t.Fatalf("tiles before connecting: %s", p)
	}
	for _, s := range []string{"/static/providers/imdb.svg", "/static/providers/tmdb.svg", "/static/providers/musicbrainz.svg", "/static/providers/openlibrary.svg"} {
		if resp, err := http.Get(srv.URL + s); err != nil || resp.StatusCode != http.StatusOK {
			t.Fatalf("logo %s: %v", s, resp)
		}
	}
	if p := get("/settings/providers?p=tmdb"); !strings.Contains(p, "No TMDB key in use") || !strings.Contains(p, `name="tmdb_api_key"`) {
		t.Fatalf("tmdb panel: %s", p)
	}
	// Starting a catalog that is off is refused.
	if err := a.StartCatalog("imdb"); err == nil {
		t.Fatal("a disabled catalog started")
	}
	if p := get("/settings/providers?p=imdb"); !strings.Contains(p, `action="/settings/providers/imdb/connect"`) || !strings.Contains(p, `aria-current="true"`) {
		t.Fatalf("imdb panel: %s", p)
	}
	w.post("/settings/providers/imdb/connect", url.Values{"opt_min_votes": {"1"}})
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
	// IMDb and TMDB (shared key) are green; the other two still ask to connect.
	p = get("/settings/providers?p=imdb")
	if strings.Count(p, `class="ptile on"`) != 2 || strings.Count(p, "Click to connect") != tileCatalogs()-2+len(liveDefs) || !strings.Contains(p, "/settings/providers/imdb/disconnect") {
		t.Fatalf("tiles after connecting IMDb: %s", p)
	}
	if p := get("/settings/providers?p=tmdb"); !strings.Contains(p, "shared TMDB key") || !strings.Contains(p, "Download the TMDB catalog") {
		t.Fatalf("tmdb panel with the shared key: %s", p)
	}
	// The TMDB catalog downloads one title per API call: never with the shared key.
	w.post("/settings/providers/tmdb/connect", url.Values{"catalog": {"on"}})
	if err := a.StartCatalog("tmdb"); err == nil || !strings.Contains(err.Error(), "own TMDB key") {
		t.Fatalf("tmdb catalog with the shared key: %v", err)
	}
	_ = a.SaveCatalog(ctx, "tmdb", false, nil)
	// Disconnect: the catalog is off, its data stays.
	w.post("/settings/providers/imdb/disconnect", url.Values{})
	if a.CatalogEnabled("imdb") || a.MetaDBs["imdb"].Count(ctx)["movie"] == 0 {
		t.Fatal("disconnect")
	}
	if p := get("/settings/providers"); strings.Count(p, "Click to connect") != tileCatalogs()+len(liveDefs) {
		t.Fatalf("tiles after disconnecting: %s", p)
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
		{"/setup/github", url.Values{"skip": {"1"}}},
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
	if resp.StatusCode != http.StatusOK || !strings.Contains(page, "Step 4 of 5") || !strings.Contains(page, `name="cat_imdb" checked`) ||
		!strings.Contains(page, `name="cat_musicbrainz" checked`) || !strings.Contains(page, `name="cat_openlibrary" checked`) ||
		strings.Contains(page, `name="cat_tmdb" checked`) || !strings.Contains(page, `name="tmdb_api_key"`) {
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

// Catalogs index one at a time: a second one waits, shown as waiting, until the first ends.
func TestCatalogsIndexOneAtATime(t *testing.T) {
	a := &App{}
	ctx := context.Background()
	release, ok := a.catalogTurn(ctx, "imdb", false)
	if !ok {
		t.Fatal("no turn for the first catalog")
	}
	got := make(chan func(), 1)
	go func() {
		r, _ := a.catalogTurn(ctx, "musicbrainz", false)
		got <- r
	}()
	deadline := time.Now().Add(5 * time.Second)
	for {
		a.catalogs.mu.Lock()
		phase := a.catalogs.phase["musicbrainz"]
		a.catalogs.mu.Unlock()
		if phase == catalogWaiting {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("second catalog phase %q", phase)
		}
		time.Sleep(5 * time.Millisecond)
	}
	select {
	case <-got:
		t.Fatal("the second catalog started while the first runs")
	case <-time.After(30 * time.Millisecond):
	}
	release()
	select {
	case r := <-got:
		r()
	case <-time.After(5 * time.Second):
		t.Fatal("the second catalog never started")
	}
	cctx, cancel := context.WithCancel(ctx)
	release, _ = a.catalogTurn(ctx, "imdb", false)
	defer release()
	cancel()
	if _, ok := a.catalogTurn(cctx, "tmdb", false); ok {
		t.Fatal("a turn given after shutdown")
	}
	// A backup has a turn of its own: it is not held by the catalog indexing now, but waits
	// for another backup.
	backup, ok := a.catalogTurn(ctx, "musicbrainz", true)
	if !ok {
		t.Fatal("a backup waited for an indexing catalog")
	}
	defer backup()
	if _, ok := a.catalogTurn(cctx, "openlibrary", true); ok {
		t.Fatal("two backups at once")
	}
	if a.catalogs.phase["openlibrary"] != catalogWaitingBackup {
		t.Fatalf("waiting backup phase %q", a.catalogs.phase["openlibrary"])
	}
}

// The pages never wait for the count of a big catalog: the count kept (in meta_state) is
// used while it matches the catalog's last sync; a running catalog shows the last count and
// is counted again in the background. Only a catalog never counted is counted at once.
func TestCatalogItemsDoNotWait(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a, err := New(ctx, testConfig(t), slog.New(slog.NewTextHandler(io.Discard, nil)), "test")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	db := a.MetaDBs["imdb"] // empty: a real count is 0
	if n := a.catalogItems(ctx, "imdb", db, "", false); n != 0 || db.State(ctx, "items") != "0" {
		t.Fatalf("never counted: %d, kept %q", n, db.State(ctx, "items"))
	}
	_ = db.SetState(ctx, "last_sync", "100")
	_ = db.SetState(ctx, "items", "42")
	_ = db.SetState(ctx, "items_sync", "100")
	a.catalogs.counts = nil
	if n := a.catalogItems(ctx, "imdb", db, "100", false); n != 42 {
		t.Fatalf("kept count not used: %d", n)
	}
	a.catalogs.counts = nil
	if n := a.catalogItems(ctx, "imdb", db, "100", true); n != 42 {
		t.Fatalf("running: %d, want the last count at once", n)
	}
	deadline := time.Now().Add(5 * time.Second)
	for db.State(ctx, "items") != "0" {
		if time.Now().After(deadline) {
			t.Fatal("no count in the background")
		}
		time.Sleep(10 * time.Millisecond)
	}
}
