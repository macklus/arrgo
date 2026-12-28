package web

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/macklus/arrgo/internal/store"
	"github.com/macklus/arrgo/internal/web/views"
)

// fakeCatalogs records what the setup asks of the catalogs; the methods it does not override
// panic through the nil embedded interface.
type fakeCatalogs struct {
	CatalogService
	calls   []string
	enabled map[string]bool
	indexed bool // the imdb catalog has finished importing
	working []views.Catalog
}

func (f *fakeCatalogs) CatalogActivity(context.Context) []views.Catalog { return f.working }

func (f *fakeCatalogs) CatalogInfo(context.Context) views.Providers {
	c := views.Catalog{Provider: "imdb", Label: "IMDb", Enabled: f.enabled["imdb"]}
	if f.indexed {
		c.LastSync, c.Items = time.Now(), 10
	}
	return views.Providers{Catalogs: []views.Catalog{c}}
}

func (f *fakeCatalogs) GitHubCatalogs(context.Context) views.GitHubCatalogs {
	return views.GitHubCatalogs{Repo: "me/cats", Connected: true,
		Remote: map[string]views.RemoteCatalog{"imdb": {Provider: "imdb", Label: "IMDb", Tag: "catalog-imdb-1"}}}
}

func (f *fakeCatalogs) SaveCatalog(_ context.Context, prov string, enabled bool, _ map[string]string) error {
	f.enabled[prov] = enabled
	f.calls = append(f.calls, "save "+prov+" "+boolText(enabled))
	return nil
}

func (f *fakeCatalogs) RestoreCatalogFromGitHub(prov, tag string) error {
	f.calls = append(f.calls, "restore "+prov+" "+tag)
	return nil
}

func (f *fakeCatalogs) StartCatalog(prov string) error {
	f.calls = append(f.calls, "start "+prov)
	return nil
}

// setupAtGitHub is an open-access server whose setup waits at the GitHub step.
func setupAtGitHub(t *testing.T, cs *fakeCatalogs) (*browser, store.App) {
	t.Helper()
	a := testDB(t)
	ctx := context.Background()
	a.SetSetting(ctx, SettingAuthMode, AuthOpen)
	a.SetSetting(ctx, SettingSetupStep, stepGitHub)
	ts := newTS(t, New(Options{App: a, Version: "test", Log: quietLog(), Backend: &Backend{Catalogs: cs}}))
	return newBrowser(t, ts.URL), a
}

// Importing a catalog from GitHub in the setup turns it on first, so the import goes on to
// bring it up to date with the provider at once.
func TestSetupGitHubImportTurnsCatalogOn(t *testing.T) {
	cs := &fakeCatalogs{enabled: map[string]bool{}}
	b, _ := setupAtGitHub(t, cs)
	tok := b.csrf("/setup/github")
	resp, _ := b.post("/setup/github", url.Values{"_csrf": {tok}, "import": {"1"}, "import_imdb": {"on"}})
	if resp.Header.Get("Location") != "/setup/catalogs" {
		t.Fatalf("import → %d %q", resp.StatusCode, resp.Header.Get("Location"))
	}
	if want := []string{"save imdb true", "restore imdb catalog-imdb-1"}; !slices.Equal(cs.calls, want) {
		t.Fatalf("calls %v, want %v", cs.calls, want)
	}
	// Not ticked: neither turned on nor imported.
	cs2 := &fakeCatalogs{enabled: map[string]bool{}}
	b2, _ := setupAtGitHub(t, cs2)
	tok = b2.csrf("/setup/github")
	b2.post("/setup/github", url.Values{"_csrf": {tok}, "import": {"1"}})
	if len(cs2.calls) != 0 {
		t.Fatalf("calls without a ticked catalog: %v", cs2.calls)
	}
}

// A catalog the GitHub step imported and that finished without its update is updated by the
// catalogs step, except in debug mode.
func TestSetupCatalogsUpdatesImported(t *testing.T) {
	for _, debug := range []bool{false, true} {
		cs := &fakeCatalogs{enabled: map[string]bool{"imdb": true}, indexed: true}
		b, a := setupAtGitHub(t, cs)
		a.SetSetting(context.Background(), SettingSetupStep, stepCatalogs)
		tok := b.csrf("/setup/catalogs")
		form := url.Values{"_csrf": {tok}, "cat_imdb": {"on"}}
		if debug {
			form.Set("debug", "on")
		}
		if resp, _ := b.post("/setup/catalogs", form); resp.Header.Get("Location") != "/setup/library" {
			t.Fatalf("catalogs → %d %q", resp.StatusCode, resp.Header.Get("Location"))
		}
		started := slices.Contains(cs.calls, "start imdb")
		if started == debug {
			t.Fatalf("debug %v: calls %v", debug, cs.calls)
		}
	}
}

// The home page warns everyone, highlighted, while no download source is enabled; the
// administrator gets a link to add one.
func TestHomeNoSourcesWarning(t *testing.T) {
	ts, a := testServer(t)
	ctx := context.Background()
	createUser(t, a, "admin", "admin password", "admin")
	createUser(t, a, "alice", "alice password", "user")
	admin := newBrowser(t, ts.URL)
	admin.login("admin", "admin password")
	user := newBrowser(t, ts.URL)
	user.login("alice", "alice password")

	_, body := admin.get("/ui/dashboard")
	if !strings.Contains(body, `class="nosrc" role="alert"`) || !strings.Contains(body, "No download source yet") ||
		!strings.Contains(body, `href="/settings/sources">Add a download source`) {
		t.Fatalf("admin without sources: %s", body)
	}
	if _, body := user.get("/ui/dashboard"); !strings.Contains(body, "No download source yet") ||
		!strings.Contains(body, "Ask the administrator") || strings.Contains(body, `href="/settings/sources"`) {
		t.Fatalf("user without sources: %s", body)
	}

	id, _ := a.SaveComponent(ctx, store.TableSources, store.Component{Type: "telegram", Name: "Channel", Config: map[string]string{}})
	if _, body := admin.get("/ui/dashboard"); !strings.Contains(body, "All your download sources are disabled") ||
		!strings.Contains(body, "Open download sources") {
		t.Fatalf("admin with a disabled source: %s", body)
	}

	a.SaveComponent(ctx, store.TableSources, store.Component{ID: id, Type: "telegram", Name: "Channel", Enabled: true, Config: map[string]string{}})
	for _, br := range []*browser{admin, user} {
		if resp, body := br.get("/ui/dashboard"); resp.StatusCode != http.StatusOK || strings.Contains(body, "nosrc") {
			t.Fatalf("warning with an enabled source: %d", resp.StatusCode)
		}
	}
}

// While the catalogs imported from GitHub download, the next steps show a bar for each that
// refreshes itself; once they finish the panel is empty and stops polling.
func TestSetupProgress(t *testing.T) {
	cs := &fakeCatalogs{enabled: map[string]bool{"imdb": true}, working: []views.Catalog{
		{Provider: "imdb", Label: "IMDb", Running: true, Task: "importing", Phase: "Importing from GitHub: 1.0 GiB of 4.0 GiB", Fraction: 0.25},
		{Provider: "musicbrainz", Label: "MusicBrainz", Running: true, Waiting: true, Task: "backing up", Fraction: -1},
	}}
	b, a := setupAtGitHub(t, cs)
	a.SetSetting(context.Background(), SettingSetupStep, stepCatalogs)
	_, body := b.get("/setup/catalogs")
	for _, want := range []string{`id="setup-progress"`, `hx-get="/setup/progress"`, `class="spin"`, `value="25"`,
		"Importing from GitHub: 1.0 GiB of 4.0 GiB", "<strong>Next:</strong> MusicBrainz (backing up)", "IMDb <small>catalog · importing</small>"} {
		if !strings.Contains(body, want) {
			t.Fatalf("catalogs step lacks %q: %s", want, body)
		}
	}
	if resp, body := b.get("/setup/progress"); resp.StatusCode != http.StatusOK || !strings.Contains(body, `value="25"`) || strings.Contains(body, "<html") {
		t.Fatalf("progress fragment: %d %s", resp.StatusCode, body)
	}
	a.SetSetting(context.Background(), SettingSetupStep, stepLibrary)
	if _, body := b.get("/setup/library"); !strings.Contains(body, `hx-get="/setup/progress"`) {
		t.Fatal("library step without the progress panel")
	}
	cs.working = nil
	if _, body := b.get("/setup/progress"); !strings.Contains(body, `id="setup-progress" hidden`) || strings.Contains(body, "hx-get") {
		t.Fatalf("finished: %s", body)
	}
	a.SetSetting(context.Background(), SettingSetupStep, stepDone)
	if resp, _ := b.get("/setup/progress"); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("after the setup: %d", resp.StatusCode)
	}
}

func (f *fakeCatalogs) SkipCatalog(prov string) error {
	f.calls = append(f.calls, "skip "+prov)
	return nil
}

// The home page offers administrators a Skip button on a catalog indexing or updating (running
// or waiting its turn), not on a backup; other users get none.
func TestHomeSkipCatalog(t *testing.T) {
	a := testDB(t)
	cs := &fakeCatalogs{enabled: map[string]bool{}, working: []views.Catalog{
		{Provider: "imdb", Label: "IMDb", Running: true, Task: "updating", Fraction: 0.5},
		{Provider: "tmdb", Label: "TMDB", Running: true, Waiting: true, Task: "indexing", Fraction: -1},
		{Provider: "musicbrainz", Label: "MusicBrainz", Running: true, Waiting: true, Task: "backing up", Fraction: -1},
	}}
	ts := newTS(t, New(Options{App: a, Version: "test", Log: quietLog(), Backend: &Backend{Catalogs: cs}}))
	createUser(t, a, "admin", "admin password", "admin")
	createUser(t, a, "alice", "alice password", "user")
	admin := newBrowser(t, ts.URL)
	admin.login("admin", "admin password")
	for _, path := range []string{"/ui/dashboard", "/ui/indexing"} {
		_, body := admin.get(path)
		for _, want := range []string{`action="/settings/providers/imdb/skip"`, `action="/settings/providers/tmdb/skip"`, "Skip TMDB"} {
			if !strings.Contains(body, want) {
				t.Fatalf("%s lacks %q: %s", path, want, body)
			}
		}
		if strings.Contains(body, "/settings/providers/musicbrainz/skip") {
			t.Fatalf("%s offers to skip a backup", path)
		}
	}
	user := newBrowser(t, ts.URL)
	user.login("alice", "alice password")
	if _, body := user.get("/ui/dashboard"); strings.Contains(body, "/skip") {
		t.Fatal("a user is offered Skip")
	}
	tok := admin.csrf("/")
	resp, _ := admin.post("/settings/providers/imdb/skip", url.Values{"_csrf": {tok}, "back": {"/"}})
	if resp.Header.Get("Location") != "/" || !slices.Equal(cs.calls, []string{"skip imdb"}) {
		t.Fatalf("skip from home → %q, calls %v", resp.Header.Get("Location"), cs.calls)
	}
	resp, _ = admin.post("/settings/providers/tmdb/skip", url.Values{"_csrf": {tok}})
	if !strings.HasPrefix(resp.Header.Get("Location"), "/settings/providers?p=tmdb") {
		t.Fatalf("skip from the panel → %q", resp.Header.Get("Location"))
	}
	if resp, _ := user.post("/settings/providers/imdb/skip", url.Values{"_csrf": {user.csrf("/")}}); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("a user skipped: %d", resp.StatusCode)
	}
}
