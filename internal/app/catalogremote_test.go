package app

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/macklus/arrgo/internal/catalog/metanode/metanodetest"
	"github.com/macklus/arrgo/internal/kit/config"
	"github.com/macklus/arrgo/internal/kit/ghrelease/ghreleasetest"
	"github.com/macklus/arrgo/internal/web/views"
)

// uploadNow presses Upload now and waits for the backup it makes and the upload.
func uploadNow(t *testing.T, a *App, prov string) {
	t.Helper()
	if err := a.UploadCatalog(prov); err != nil {
		t.Fatal(err)
	}
	waitCatalog(t, a, prov)
	waitUpload(t, a, prov)
}

func waitUpload(t *testing.T, a *App, prov string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for a.uploadRunning(prov) {
		if time.Now().After(deadline) {
			t.Fatalf("%s still uploading", prov)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// The catalogs' backups go to the owner's private GitHub repository as releases: uploaded
// by hand as a draft, published once complete, the older release deleted; a cut upload goes
// on from the parts already there. With the repository connected a catalog it holds is only
// updated from there, never from the provider. A new installation imports them in the setup,
// without touching its settings or downloading the provider's dump again.
func TestCatalogGitHub(t *testing.T) {
	dumps := metanodetest.New(t)
	gh := ghreleasetest.New(t)
	old := catalogPushRetryWait
	catalogPushRetryWait = 10 * time.Millisecond
	defer func() { catalogPushRetryWait = old }()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	conf := func() config.Config {
		c := testConfig(t)
		c.Metanode.MusicBrainz.DumpURL = dumps.URL + "/mb"
		return c
	}
	dumpPath := "/mb/" + dumps.MBDump + "/release-group.tar.xz"
	const prefix = githubTagPrefix + "musicbrainz-"

	a, err := New(ctx, conf(), log, "test")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	a.ctx, a.githubAPI = ctx, gh.URL

	// Indexed before the repository is connected: with it connected arrgo indexes nothing.
	_ = a.SaveCatalog(ctx, "musicbrainz", true, nil)
	if err := a.StartCatalog("musicbrainz"); err != nil {
		t.Fatal(err)
	}
	waitCatalog(t, a, "musicbrainz")
	n := a.MetaDBs["musicbrainz"].Count(ctx)["music"]
	if n == 0 {
		t.Fatal("first indexing: no titles")
	}

	// Connecting checks the repository and the token.
	gh.Private = false
	if err := a.ConnectGitHub(ctx, "me/catalogs", gh.Token); err == nil || !strings.Contains(err.Error(), "public") {
		t.Fatalf("public repository: %v", err)
	}
	gh.Private, gh.Empty = true, true
	if err := a.ConnectGitHub(ctx, "me/catalogs", gh.Token); err == nil || !strings.Contains(err.Error(), "README") {
		t.Fatalf("empty repository: %v", err)
	}
	gh.Empty, gh.ReadOnly = false, true
	if err := a.ConnectGitHub(ctx, "me/catalogs", gh.Token); err == nil {
		t.Fatal("a read-only token connected")
	}
	gh.ReadOnly = false
	gh.Expires = time.Now().Add(72 * time.Hour).UTC().Format("2006-01-02 15:04:05 MST")
	if err := a.ConnectGitHub(ctx, "https://github.com/me/catalogs", gh.Token); err != nil {
		t.Fatal(err)
	}
	if a.Repo.Setting(ctx, SettingGitHubRepo, "") != "me/catalogs" || a.GitHubCatalogs(ctx).Expires.IsZero() {
		t.Fatal("repository not stored")
	}

	// Not in the repository yet, and not uploaded by itself.
	failed := false
	gh.FailUpload = func(name string) bool {
		if strings.HasSuffix(name, ".000") && !failed {
			failed = true
			return true
		}
		return false
	}
	if len(gh.Published(prefix)) != 0 {
		t.Fatalf("uploaded by itself: %d releases", len(gh.Published(prefix)))
	}
	// Uploaded by hand (the first part fails once and is sent again).
	uploadNow(t, a, "musicbrainz")
	pub := gh.Published(prefix)
	if !failed || len(pub) != 1 || len(pub[0].Assets) < 2 || gh.Drafts() != 0 {
		t.Fatalf("upload: failed once %v, published %d, drafts %d (%s)", failed, len(pub), gh.Drafts(),
			a.Repo.Setting(ctx, catalogKey("musicbrainz", "github_result"), ""))
	}
	first := pub[0].Tag
	// Now it is in the repository: Update now checks GitHub, finds nothing newer and neither
	// asks the provider nor uploads.
	dumps.Mu.Lock()
	latest := dumps.Calls["/mb/LATEST"]
	dumps.Mu.Unlock()
	if err := a.StartCatalog("musicbrainz"); err != nil {
		t.Fatal(err)
	}
	waitCatalog(t, a, "musicbrainz")
	waitUpload(t, a, "musicbrainz")
	dumps.Mu.Lock()
	latest = dumps.Calls["/mb/LATEST"] - latest
	dumps.Mu.Unlock()
	if pub := gh.Published(prefix); len(pub) != 1 || pub[0].Tag != first || latest != 0 ||
		!strings.Contains(a.Repo.Setting(ctx, catalogKey("musicbrainz", "github_result"), ""), "nothing newer") {
		t.Fatalf("update with the catalog in GitHub: provider asked %d times (%s)", latest,
			a.Repo.Setting(ctx, catalogKey("musicbrainz", "github_result"), ""))
	}

	// From the Backups page: the repository, the token's expiry and the catalog in GitHub.
	srv := httptest.NewServer(a.Web)
	defer srv.Close()
	jar, _ := cookiejar.New(nil)
	w := &webClient{t: t, base: srv.URL, c: &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	w.setup()
	if _, _, p := w.get("/settings/backups"); !strings.Contains(p, "Connected to me/catalogs") ||
		!strings.Contains(p, "The token expires") || !strings.Contains(p, `name="name" value="`+first+`"`) || strings.Contains(p, gh.Token) {
		t.Fatalf("backups page: %s", p)
	}
	// A new backup uploaded by hand replaces the release.
	if err := a.BackUpCatalog("musicbrainz"); err != nil {
		t.Fatal(err)
	}
	waitCatalog(t, a, "musicbrainz")
	w.post("/settings/backups/catalogs/musicbrainz/upload", url.Values{})
	waitUpload(t, a, "musicbrainz")
	pub = gh.Published(prefix)
	if len(pub) != 1 || pub[0].Tag == first || gh.Tags[first] {
		t.Fatalf("the older release must be deleted: %d published", len(pub))
	}
	second := pub[0].Tag

	// A cut upload leaves a draft; the published release stays the whole one. The next try
	// sends only what is missing.
	gh.FailUpload = func(name string) bool { return name == "manifest.json" }
	if err := a.BackUpCatalog("musicbrainz"); err != nil {
		t.Fatal(err)
	}
	waitCatalog(t, a, "musicbrainz")
	if err := a.UploadCatalog("musicbrainz"); err != nil {
		t.Fatal(err)
	}
	waitUpload(t, a, "musicbrainz")
	if pub := gh.Published(prefix); len(pub) != 1 || pub[0].Tag != second || gh.Drafts() != 1 ||
		!strings.Contains(a.Repo.Setting(ctx, catalogKey("musicbrainz", "github_result"), ""), "Upload failed") {
		t.Fatalf("cut upload: drafts %d", gh.Drafts())
	}
	gh.FailUpload = nil
	gh.Mu.Lock()
	before := gh.Uploads
	gh.Mu.Unlock()
	// As at a restart: the pending upload goes on.
	_ = a.Repo.SetSetting(ctx, catalogKey("musicbrainz", "github_pending"), a.localBackups("musicbrainz")[0].Name)
	a.resumeUploads(ctx)
	waitUpload(t, a, "musicbrainz")
	gh.Mu.Lock()
	sent := gh.Uploads - before
	gh.Mu.Unlock()
	if pub := gh.Published(prefix); len(pub) != 1 || pub[0].Tag == second || gh.Drafts() != 0 || sent != 1 {
		t.Fatalf("resumed upload: sent %d files again, drafts %d", sent, gh.Drafts())
	}
	tag := gh.Published(prefix)[0].Tag

	// A new installation imports it in the setup: titles and sync state, nothing of the app.
	b, err := New(ctx, conf(), log, "test")
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	b.ctx, b.githubAPI = ctx, gh.URL
	srv2 := httptest.NewServer(b.Web)
	defer srv2.Close()
	jar2, _ := cookiejar.New(nil)
	w2 := &webClient{t: t, base: srv2.URL, c: &http.Client{Jar: jar2, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	tok := w2.csrf("/setup")
	postSetup := func(path string, form url.Values) string {
		form.Set("_csrf", tok)
		resp, err := w2.c.PostForm(srv2.URL+path, form)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.Header.Get("Location")
	}
	postSetup("/setup", url.Values{"username": {"admin"}})
	if loc := postSetup("/setup/language", url.Values{"language": {""}, "force_language": {"new"}}); loc != "/setup/github" {
		t.Fatalf("after the language: %q", loc)
	}
	if _, _, p := w2.get("/setup/github"); !strings.Contains(p, "Your catalogs on GitHub") || !strings.Contains(p, `name="token"`) {
		t.Fatalf("github step: %s", p)
	}
	if loc := postSetup("/setup/github", url.Values{"connect": {"1"}, "repo": {"me/catalogs"}, "token": {gh.Token}}); loc != "/setup/github" {
		t.Fatalf("connect: %q", loc)
	}
	if _, _, p := w2.get("/setup/github"); !strings.Contains(p, `name="import_musicbrainz" checked`) {
		t.Fatalf("catalogs found: %s", p)
	}
	dumps.Mu.Lock()
	askedBefore := dumps.Calls["/mb/LATEST"]
	dumps.Mu.Unlock()
	if loc := postSetup("/setup/github", url.Values{"import": {"1"}, "import_musicbrainz": {"on"}}); loc != "/setup/catalogs" {
		t.Fatalf("import: %q", loc)
	}
	waitCatalog(t, b, "musicbrainz")
	db := b.MetaDBs["musicbrainz"]
	if got := db.Count(ctx)["music"]; got != n || db.State(ctx, "dump") != dumps.MBDump {
		t.Fatalf("imported %d titles, want %d (%s)", got, n, b.Repo.Setting(ctx, catalogKey("musicbrainz", "backup_result"), ""))
	}
	if !b.CatalogEnabled("musicbrainz") {
		t.Fatal("importing in the setup did not turn the catalog on")
	}
	// The imported catalog is used as it is: no update (nor its automatic backup) after it.
	dumps.Mu.Lock()
	asked := dumps.Calls["/mb/LATEST"] - askedBefore
	dumps.Mu.Unlock()
	if r := b.Repo.Setting(ctx, catalogKey("musicbrainz", "backup_result"), ""); asked != 0 || !strings.HasPrefix(r, "Imported") {
		t.Fatalf("updated after the import: provider asked %d times, %q", asked, r)
	}
	// The schedule never updates it from the provider, however old it is.
	lastSync := db.State(ctx, "last_sync")
	_ = db.SetState(ctx, "last_sync", strconv.FormatInt(time.Now().Add(-30*24*time.Hour).Unix(), 10))
	b.updateCatalogs(ctx)
	if b.catalogRunning("musicbrainz") {
		t.Fatal("the schedule updated a catalog that comes from GitHub")
	}
	// The nightly update finds the backup in GitHub newer than the catalog and imports it.
	if _, err := b.UpdateFromGitHub(ctx); err != nil {
		t.Fatal(err)
	}
	waitCatalog(t, b, "musicbrainz")
	if db.State(ctx, "last_sync") != lastSync || !strings.Contains(b.Repo.Setting(ctx, catalogKey("musicbrainz", "github_result"), ""), "imported") {
		t.Fatalf("newer backup in GitHub not imported (%s)", b.Repo.Setting(ctx, catalogKey("musicbrainz", "github_result"), ""))
	}
	if _, _, p := w2.get("/setup/catalogs"); !strings.Contains(p, `name="cat_musicbrainz" checked`) || !strings.Contains(p, "Already indexed") {
		t.Fatalf("catalogs step after the import: %s", p)
	}
	dumps.Mu.Lock()
	downloads := dumps.Calls[dumpPath]
	dumps.Mu.Unlock()
	if downloads != 1 {
		t.Fatalf("the dump was downloaded %d times", downloads)
	}
	if err := b.RestoreCatalogFromGitHub("musicbrainz", "arrgo-catalog-imdb-x"); err == nil {
		t.Fatal("a release of another catalog imported")
	}
	_ = tag
}

// A failed import from GitHub keeps what the catalog had, and never indexes it from the
// provider instead: with the repository connected arrgo indexes nothing, even for a catalog
// that is on and was never indexed (as the setup leaves it).
func TestCatalogGitHubImportFails(t *testing.T) {
	dumps := metanodetest.New(t)
	gh := ghreleasetest.New(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	conf := func() config.Config {
		c := testConfig(t)
		c.Metanode.MusicBrainz.DumpURL = dumps.URL + "/mb"
		return c
	}
	dumpPath := "/mb/" + dumps.MBDump + "/release-group.tar.xz"
	openApp := func(connect bool) *App {
		a, err := New(ctx, conf(), log, "test")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { a.Close() })
		a.ctx, a.githubAPI = ctx, gh.URL
		if connect {
			if err := a.ConnectGitHub(ctx, "me/catalogs", gh.Token); err != nil {
				t.Fatal(err)
			}
		}
		return a
	}
	open := func() *App { return openApp(true) }
	a := openApp(false)
	_ = a.SaveCatalog(ctx, "musicbrainz", true, nil)
	if err := a.StartCatalog("musicbrainz"); err != nil {
		t.Fatal(err)
	}
	waitCatalog(t, a, "musicbrainz")
	if err := a.ConnectGitHub(ctx, "me/catalogs", gh.Token); err != nil {
		t.Fatal(err)
	}
	uploadNow(t, a, "musicbrainz")
	n := a.MetaDBs["musicbrainz"].Count(ctx)["music"]
	pub := gh.Published(githubTagPrefix + "musicbrainz-")
	if len(pub) != 1 {
		t.Fatalf("%d releases", len(pub))
	}
	tag := pub[0].Tag
	gh.Mu.Lock()
	for _, as := range pub[0].Assets {
		if as.Name != "manifest.json" {
			as.Data[len(as.Data)/2] ^= 0xff // damaged in GitHub
		}
	}
	gh.Mu.Unlock()
	dumps.Mu.Lock()
	before := dumps.Calls[dumpPath]
	dumps.Mu.Unlock()

	// Off: the import fails and nothing else happens.
	off := open()
	if err := off.RestoreCatalogFromGitHub("musicbrainz", tag); err != nil {
		t.Fatal(err)
	}
	waitCatalog(t, off, "musicbrainz")
	if got := off.MetaDBs["musicbrainz"].Count(ctx)["music"]; got != 0 ||
		!strings.Contains(off.Repo.Setting(ctx, catalogKey("musicbrainz", "backup_result"), ""), "Restore failed") {
		t.Fatalf("catalog off: %d titles (%s)", got, off.Repo.Setting(ctx, catalogKey("musicbrainz", "backup_result"), ""))
	}

	// On and never indexed, as the setup leaves it: still not indexed from the provider.
	on := open()
	_ = on.SaveCatalog(ctx, "musicbrainz", true, nil)
	if err := on.RestoreCatalogFromGitHub("musicbrainz", tag); err != nil {
		t.Fatal(err)
	}
	waitCatalog(t, on, "musicbrainz")
	db := on.MetaDBs["musicbrainz"]
	dumps.Mu.Lock()
	downloads := dumps.Calls[dumpPath] - before
	dumps.Mu.Unlock()
	if got := db.Count(ctx)["music"]; got != 0 || db.State(ctx, "last_sync") != "" || downloads != 0 ||
		!strings.Contains(on.Repo.Setting(ctx, catalogKey("musicbrainz", "backup_result"), ""), "Restore failed") {
		t.Fatalf("catalog on: %d titles, dump downloaded %d times (%s)", got, downloads,
			on.Repo.Setting(ctx, catalogKey("musicbrainz", "backup_result"), ""))
	}

	// Already indexed: a failed import keeps its titles and indexes nothing again.
	if err := a.RestoreCatalogFromGitHub("musicbrainz", tag); err != nil {
		t.Fatal(err)
	}
	waitCatalog(t, a, "musicbrainz")
	dumps.Mu.Lock()
	again := dumps.Calls[dumpPath] - before
	dumps.Mu.Unlock()
	if a.MetaDBs["musicbrainz"].Count(ctx)["music"] != n || again != 0 ||
		!strings.Contains(a.Repo.Setting(ctx, catalogKey("musicbrainz", "backup_result"), ""), "Restore failed") {
		t.Fatalf("indexed catalog: dump downloaded %d times (%s)", again, a.Repo.Setting(ctx, catalogKey("musicbrainz", "backup_result"), ""))
	}
}

// "Upload now" pressed while the catalog is being backed up is not refused: that backup is
// uploaded when it ends. While it updates, it is refused with the reason. Idle and with a
// current backup, that backup is uploaded without a new one.
func TestCatalogUploadDuringBackup(t *testing.T) {
	dumps := metanodetest.New(t)
	gh := ghreleasetest.New(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c := testConfig(t)
	c.Metanode.MusicBrainz.DumpURL = dumps.URL + "/mb"
	a, err := New(ctx, c, slog.New(slog.NewTextHandler(io.Discard, nil)), "test")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	a.ctx, a.githubAPI = ctx, gh.URL
	_ = a.SaveCatalog(ctx, "musicbrainz", true, map[string]string{"albums_only": "true"})
	indexing := a.turnChan(false)
	indexing <- struct{}{} // another catalog indexes: this one waits, updating
	if err := a.StartCatalog("musicbrainz"); err != nil {
		t.Fatal(err)
	}
	// Connected while it indexes (with the repository connected arrgo starts no indexing).
	if err := a.ConnectGitHub(ctx, "me/catalogs", gh.Token); err != nil {
		t.Fatal(err)
	}
	if err := a.UploadCatalog("musicbrainz"); err == nil || !strings.Contains(err.Error(), "now: upload it when that ends") {
		t.Fatalf("upload while it runs: %v", err)
	}
	<-indexing
	waitCatalog(t, a, "musicbrainz")

	backups := a.turnChan(true)
	backups <- struct{}{} // another catalog is backed up: this backup waits
	if err := a.BackUpCatalog("musicbrainz"); err != nil {
		t.Fatal(err)
	}
	if err := a.UploadCatalog("musicbrainz"); err != nil {
		t.Fatalf("upload during the backup refused: %v", err)
	}
	if row := uploadRow(a, ctx); !row.UploadQueued || row.CanUpload() {
		t.Fatalf("queued upload not shown: %+v", row)
	}
	<-backups
	waitCatalog(t, a, "musicbrainz")
	waitUpload(t, a, "musicbrainz")
	// The backup made while "Upload now" waited is the one in GitHub (only the newest is kept).
	pub := gh.Published(githubTagPrefix + "musicbrainz-")
	bs := a.localBackups("musicbrainz")
	if len(bs) == 0 || len(pub) != 1 || pub[0].Tag != githubTag("musicbrainz", bs[0].Name) {
		t.Fatalf("not uploaded after the backup: %d published, %d backups (%s)", len(pub), len(bs),
			a.Repo.Setting(ctx, catalogKey("musicbrainz", "github_result"), ""))
	}
	if row := uploadRow(a, ctx); row.UploadQueued || !row.CanUpload() {
		t.Fatalf("after the upload: %+v", row)
	}
}

func uploadRow(a *App, ctx context.Context) views.CatalogBackupRow {
	for _, r := range a.CatalogBackups(ctx).Rows {
		if r.Catalog.Provider == "musicbrainz" {
			return r
		}
	}
	return views.CatalogBackupRow{}
}

// Once a catalog's indexing ends it can be uploaded to GitHub: with a repository connected a
// catalog the repository lacks is indexed from the provider but not uploaded by itself (it
// would then stop being kept from the provider), the Backups page offers the upload (not while
// it runs), and Upload now uploads it, then its current backup again.
func TestUploadAfterIndexing(t *testing.T) {
	dumps := metanodetest.New(t)
	gh := ghreleasetest.New(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c := testConfig(t)
	c.Metanode.MusicBrainz.DumpURL = dumps.URL + "/mb"
	a, err := New(ctx, c, slog.New(slog.NewTextHandler(io.Discard, nil)), "test")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	a.ctx, a.githubAPI = ctx, gh.URL
	_ = a.SaveCatalog(ctx, "musicbrainz", true, map[string]string{"albums_only": "true"})
	if err := a.StartCatalog("musicbrainz"); err != nil {
		t.Fatal(err)
	}
	// Connected while it indexes (with the repository connected arrgo starts no indexing).
	if err := a.ConnectGitHub(ctx, "me/catalogs", gh.Token); err != nil {
		t.Fatal(err)
	}
	if row := uploadRow(a, ctx); row.CanUpload() {
		t.Fatalf("upload offered while it indexes: %+v", row)
	}
	waitCatalog(t, a, "musicbrainz")
	waitUpload(t, a, "musicbrainz")
	prefix := githubTagPrefix + "musicbrainz-"
	if pub := gh.Published(prefix); len(pub) != 0 {
		t.Fatalf("uploaded by itself after its first indexing: %d", len(pub))
	}
	// The nightly update, Save and update now and Update now only download: a catalog not in
	// GitHub is never synced from the provider, however old it is.
	db := a.MetaDBs["musicbrainz"]
	lastSync := db.State(ctx, "last_sync")
	_ = db.SetState(ctx, "last_sync", strconv.FormatInt(time.Now().Add(-30*24*time.Hour).Unix(), 10))
	dumps.Mu.Lock()
	latest := dumps.Calls["/mb/LATEST"]
	dumps.Mu.Unlock()
	if _, err := a.updateFromGitHubAll(ctx); err != nil {
		t.Fatal(err)
	}
	waitCatalog(t, a, "musicbrainz")
	if _, err := a.UpdateFromGitHub(ctx); err != nil {
		t.Fatal(err)
	}
	waitCatalog(t, a, "musicbrainz")
	if err := a.StartCatalog("musicbrainz"); err != nil {
		t.Fatal(err)
	}
	waitCatalog(t, a, "musicbrainz")
	dumps.Mu.Lock()
	latest = dumps.Calls["/mb/LATEST"] - latest
	dumps.Mu.Unlock()
	if r := a.Repo.Setting(ctx, catalogKey("musicbrainz", "github_result"), ""); latest != 0 || !strings.Contains(r, "not in the repository") {
		t.Fatalf("a catalog not in GitHub synced by the GitHub update: provider asked %d times (%s)", latest, r)
	}
	// Nor does start-up resume a first indexing from the provider while a repository is connected.
	_ = db.SetState(ctx, "last_sync", "")
	_ = a.Repo.SetSetting(ctx, catalogKey("musicbrainz", "first"), "index")
	dumps.Mu.Lock()
	latest = dumps.Calls["/mb/LATEST"]
	dumps.Mu.Unlock()
	a.resumeCatalogs(ctx)
	waitCatalog(t, a, "musicbrainz")
	dumps.Mu.Lock()
	latest = dumps.Calls["/mb/LATEST"] - latest
	dumps.Mu.Unlock()
	if latest != 0 || db.State(ctx, "last_sync") != "" {
		t.Fatalf("start-up indexed a catalog not in GitHub: provider asked %d times", latest)
	}
	_ = db.SetState(ctx, "last_sync", lastSync)
	row := uploadRow(a, ctx)
	if !row.CanUpload() || row.UploadLabel() != "Back up and upload" || row.Catalog.Running {
		t.Fatalf("after the indexing: %+v", row)
	}
	uploadNow(t, a, "musicbrainz")
	if row := uploadRow(a, ctx); row.UploadLabel() != "Upload now" {
		t.Fatalf("after the upload: %+v", row)
	}
	uploadNow(t, a, "musicbrainz")
	if r := a.Repo.Setting(ctx, catalogKey("musicbrainz", "github_result"), ""); !strings.HasPrefix(r, "Uploaded") {
		t.Fatalf("Upload now: %q", r)
	}
	if pub := gh.Published(prefix); len(pub) != 1 {
		t.Fatalf("releases after uploading again: %d (only the newest is kept)", len(pub))
	}
}
