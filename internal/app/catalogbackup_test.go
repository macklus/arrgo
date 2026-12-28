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

	"github.com/macklus/arrgo/internal/catalog/metanode/metanodetest"
	"github.com/macklus/arrgo/internal/kit/config"
	"github.com/macklus/arrgo/internal/store"
)

// A catalog is backed up apart from app.db and restored into an instance that lost its
// /config: same titles, same options, and its update goes on from the backup instead of
// downloading the dump again. A catalog database that does not open is moved aside at
// start-up and its backup restored; without a backup it waits for an admin.
func TestCatalogBackupRestore(t *testing.T) {
	dumps := metanodetest.New(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	backups := t.TempDir() // another disk
	conf := func() config.Config {
		c := testConfig(t)
		c.Metanode.MusicBrainz.DumpURL = dumps.URL + "/mb"
		c.Backup.CatalogDir = backups
		return c
	}
	dumpPath := "/mb/" + dumps.MBDump + "/release-group.tar.xz"

	a, err := New(ctx, conf(), log, "test")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	a.ctx = ctx
	if err := a.BackUpCatalog("musicbrainz"); err == nil {
		t.Fatal("a catalog never indexed was backed up")
	}
	_ = a.SaveCatalog(ctx, "musicbrainz", true, map[string]string{"albums_only": "true"})
	if err := a.StartCatalog("musicbrainz"); err != nil {
		t.Fatal(err)
	}
	waitCatalog(t, a, "musicbrainz")
	n := a.MetaDBs["musicbrainz"].Count(ctx)["music"]
	lastSync := a.MetaDBs["musicbrainz"].State(ctx, "last_sync")
	if n == 0 || lastSync == "" {
		t.Fatalf("not indexed: %d", n)
	}

	// From the Backups page.
	a.Start(ctx)
	srv := httptest.NewServer(a.Web)
	defer srv.Close()
	jar, _ := cookiejar.New(nil)
	w := &webClient{t: t, base: srv.URL, c: &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	w.setup()
	if _, _, p := w.get("/settings/backups"); !strings.Contains(p, "Local catalogs") || !strings.Contains(p, `action="/settings/backups/catalogs/musicbrainz"`) {
		t.Fatalf("backups page: %s", p)
	}
	w.post("/settings/backups/catalogs/musicbrainz", url.Values{})
	waitCatalog(t, a, "musicbrainz")
	// A second backup replaces the first one (backup.catalog_keep: 1).
	if err := a.BackUpCatalog("musicbrainz"); err != nil {
		t.Fatal(err)
	}
	waitCatalog(t, a, "musicbrainz")
	bs := a.catalogBackups("musicbrainz")
	if len(bs) != 1 || bs[0].Items != n || bs[0].LastSync.IsZero() {
		t.Fatalf("backups %+v (%s)", bs, a.Repo.Setting(ctx, "catalog.musicbrainz.backup_result", ""))
	}
	if _, _, p := w.get("/settings/backups"); !strings.Contains(p, "Restore") || !strings.Contains(p, "Backed up") {
		t.Fatalf("backups page after backup: %s", p)
	}
	w.post("/settings/backups/catalogs/auto", url.Values{"auto": {"on"}})
	if a.Repo.Setting(ctx, SettingCatalogBackupAuto, "") != "true" {
		t.Fatal("automatic backups not saved")
	}

	// A new /config (app.db and catalogs lost), the same backup folder. Importing changes only
	// the catalog's titles: it stays off, with its own options, and is not updated.
	b, err := New(ctx, conf(), log, "test")
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	b.ctx = ctx
	var row *struct{ backups int }
	for _, r := range b.CatalogBackups(ctx).Rows {
		if r.Catalog.Provider == "musicbrainz" {
			row = &struct{ backups int }{len(r.Backups)}
		}
	}
	if row == nil || row.backups != 1 {
		t.Fatalf("backups seen by the new instance: %+v", row)
	}
	if err := b.RestoreCatalog("musicbrainz", "nope"); err == nil {
		t.Fatal("unknown backup restored")
	}
	if err := b.RestoreCatalog("musicbrainz", bs[0].Name); err != nil {
		t.Fatal(err)
	}
	waitCatalog(t, b, "musicbrainz")
	db := b.MetaDBs["musicbrainz"]
	if got := db.Count(ctx)["music"]; got != n {
		t.Fatalf("restored %d titles, want %d (%s)", got, n, b.Repo.Setting(ctx, "catalog.musicbrainz.backup_result", ""))
	}
	if b.CatalogEnabled("musicbrainz") || b.Repo.Setting(ctx, "catalog.musicbrainz.albums_only", "") != "" {
		t.Fatal("importing a catalog changed the app's settings")
	}
	if db.State(ctx, "dump") != dumps.MBDump || db.State(ctx, "last_sync") != lastSync {
		t.Fatal("sync state not restored")
	}
	dumps.Mu.Lock()
	downloads, asked := dumps.Calls[dumpPath], dumps.Calls["/mb/LATEST"]
	dumps.Mu.Unlock()
	if downloads != 1 || asked != 1 {
		t.Fatalf("a catalog that is off must not be updated: dump %d, LATEST %d", downloads, asked)
	}
	// Turned on by the owner, it updates from the backup instead of downloading the dump again.
	_ = b.SaveCatalog(ctx, "musicbrainz", true, nil)
	if err := b.StartCatalog("musicbrainz"); err != nil {
		t.Fatal(err)
	}
	waitCatalog(t, b, "musicbrainz")
	dumps.Mu.Lock()
	downloads, asked = dumps.Calls[dumpPath], dumps.Calls["/mb/LATEST"]
	dumps.Mu.Unlock()
	if downloads != 1 || asked != 2 || db.Count(ctx)["music"] != n {
		t.Fatalf("the update must go on from the backup: dump downloaded %d times, LATEST asked %d", downloads, asked)
	}

	// A plain database file of the provider, dropped in its folder, is imported too; one of
	// another provider is refused.
	mbDir := filepath.Join(backups, "musicbrainz")
	if err := store.Backup(ctx, a.MetaDBs["musicbrainz"].R, filepath.Join(mbDir, "meta-musicbrainz.db")); err != nil {
		t.Fatal(err)
	}
	if err := store.Backup(ctx, a.MetaDBs["imdb"].R, filepath.Join(mbDir, "wrong.db")); err != nil {
		t.Fatal(err)
	}
	e, err := New(ctx, conf(), log, "test")
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	e.ctx = ctx
	files := map[string]string{}
	for _, f := range e.catalogBackups("musicbrainz") {
		if f.File {
			files[f.Name] = f.Problem
		}
	}
	if len(files) != 2 || files["meta-musicbrainz.db"] != "" || files["wrong.db"] != "a database of imdb" {
		t.Fatalf("database files %v", files)
	}
	if err := e.RestoreCatalog("musicbrainz", "wrong.db"); err == nil {
		t.Fatal("an IMDb database imported as MusicBrainz")
	}
	if err := e.RestoreCatalog("musicbrainz", "meta-musicbrainz.db"); err != nil {
		t.Fatal(err)
	}
	waitCatalog(t, e, "musicbrainz")
	if got := e.MetaDBs["musicbrainz"].Count(ctx)["music"]; got != n || e.MetaDBs["musicbrainz"].State(ctx, "dump") != dumps.MBDump {
		t.Fatalf("database file imported %d titles (%s)", got, e.Repo.Setting(ctx, "catalog.musicbrainz.backup_result", ""))
	}

	// A damaged catalog database: arrgo starts, moves it aside and restores the backup.
	cfg := conf()
	os.MkdirAll(filepath.Join(cfg.ConfigDir, "meta"), 0o750)
	os.WriteFile(cfg.MetaPath("musicbrainz"), []byte("this is not a database, it is long enough to be read as one"), 0o600)
	c, err := New(ctx, cfg, log, "test")
	if err != nil {
		t.Fatalf("a damaged catalog keeps arrgo from starting: %v", err)
	}
	defer c.Close()
	c.ctx = ctx
	_ = c.SaveCatalog(ctx, "musicbrainz", true, nil)
	c.recoverBrokenCatalogs(ctx)
	waitCatalog(t, c, "musicbrainz")
	if got := c.MetaDBs["musicbrainz"].Count(ctx)["music"]; got != n {
		t.Fatalf("damaged catalog not restored: %d titles", got)
	}
	if moved, _ := filepath.Glob(cfg.MetaPath("musicbrainz") + ".broken-*"); len(moved) != 1 {
		t.Fatalf("damaged file not kept aside: %v", moved)
	}

	// Without a backup it is not downloaded again by itself.
	cfg = conf()
	cfg.Backup.CatalogDir = t.TempDir()
	os.MkdirAll(filepath.Join(cfg.ConfigDir, "meta"), 0o750)
	os.WriteFile(cfg.MetaPath("musicbrainz"), []byte("this is not a database, it is long enough to be read as one"), 0o600)
	d, err := New(ctx, cfg, log, "test")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	d.ctx = ctx
	_ = d.SaveCatalog(ctx, "musicbrainz", true, nil)
	_ = d.Repo.SetSetting(ctx, "catalog.musicbrainz.first", "index")
	d.recoverBrokenCatalogs(ctx)
	d.resumeCatalogs(ctx)
	if d.catalogRunning("musicbrainz") || !strings.Contains(d.Repo.Setting(ctx, "catalog.musicbrainz.error", ""), "damaged") {
		t.Fatal("a damaged catalog without backup must wait for an admin")
	}
}

// A backup does not wait for another catalog's indexing, only for another backup. The home
// page names what a catalog run does: a backup is "backing up", also while it waits.
func TestCatalogBackupShownOnHome(t *testing.T) {
	dumps := metanodetest.New(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c := testConfig(t)
	c.Metanode.MusicBrainz.DumpURL = dumps.URL + "/mb"
	c.Backup.CatalogDir = t.TempDir()
	a, err := New(ctx, c, slog.New(slog.NewTextHandler(io.Discard, nil)), "test")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	a.ctx = ctx
	_ = a.SaveCatalog(ctx, "musicbrainz", true, map[string]string{"albums_only": "true"})
	if err := a.StartCatalog("musicbrainz"); err != nil {
		t.Fatal(err)
	}
	if acts := a.CatalogActivity(ctx); len(acts) != 1 || acts[0].Task != catalogTaskIndexing {
		t.Fatalf("first indexing: %+v", acts)
	}
	waitCatalog(t, a, "musicbrainz")

	// Another catalog indexing does not hold the backup: it is written at once.
	indexing := a.turnChan(false)
	indexing <- struct{}{}
	if err := a.BackUpCatalog("musicbrainz"); err != nil {
		t.Fatal(err)
	}
	waitCatalog(t, a, "musicbrainz")
	if bs := a.catalogBackups("musicbrainz"); len(bs) != 1 {
		t.Fatalf("backup while another catalog indexes: %+v (%s)", bs, a.Repo.Setting(ctx, catalogKey("musicbrainz", "backup_result"), ""))
	}
	<-indexing

	// Another catalog being backed up holds it: the backup waits for it.
	turn := a.turnChan(true)
	turn <- struct{}{}
	if err := a.BackUpCatalog("musicbrainz"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		acts := a.CatalogActivity(ctx)
		if len(acts) == 1 && acts[0].Waiting && acts[0].Task == catalogTaskBackingUp {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("backup waiting: %+v", acts)
		}
		time.Sleep(10 * time.Millisecond)
	}
	a.Start(ctx)
	srv := httptest.NewServer(a.Web)
	defer srv.Close()
	jar, _ := cookiejar.New(nil)
	w := &webClient{t: t, base: srv.URL, c: &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	w.setup()
	if _, _, p := w.get("/ui/indexing"); !strings.Contains(p, "MusicBrainz (backing up)") {
		t.Fatalf("home while the backup waits: %s", p)
	}
	<-turn
	waitCatalog(t, a, "musicbrainz")
	if r := a.Repo.Setting(ctx, catalogKey("musicbrainz", "backup_result"), ""); !strings.HasPrefix(r, "Backed up") {
		t.Fatalf("second backup: %q", r)
	}
	if acts := a.CatalogActivity(ctx); len(acts) != 0 {
		t.Fatalf("still shown after the backup: %+v", acts)
	}
}

// An admin skips a catalog's indexing, here while it waits for its turn: it stops, is not
// started again at start-up, and Start runs it again. A backup cannot be skipped.
func TestSkipCatalog(t *testing.T) {
	dumps := metanodetest.New(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c := testConfig(t)
	c.Metanode.MusicBrainz.DumpURL = dumps.URL + "/mb"
	c.Backup.CatalogDir = t.TempDir()
	a, err := New(ctx, c, slog.New(slog.NewTextHandler(io.Discard, nil)), "test")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	a.ctx = ctx
	_ = a.SaveCatalog(ctx, "musicbrainz", true, map[string]string{"albums_only": "true"})
	if err := a.SkipCatalog("musicbrainz"); err == nil {
		t.Fatal("skipped a catalog that is not running")
	}
	indexing := a.turnChan(false)
	indexing <- struct{}{} // another catalog indexes
	if err := a.StartCatalog("musicbrainz"); err != nil {
		t.Fatal(err)
	}
	if err := a.SkipCatalog("musicbrainz"); err != nil {
		t.Fatal(err)
	}
	waitCatalog(t, a, "musicbrainz")
	<-indexing
	if a.MetaDBs["musicbrainz"].State(ctx, "last_sync") != "" {
		t.Fatal("the skipped indexing ran")
	}
	if a.catalogSkipped(ctx, "musicbrainz").IsZero() {
		t.Fatal("the skip is not remembered")
	}
	a.resumeCatalogs(ctx)
	if a.catalogRunning("musicbrainz") {
		t.Fatal("a skipped first indexing started again at start-up")
	}
	if err := a.StartCatalog("musicbrainz"); err != nil {
		t.Fatal(err)
	}
	waitCatalog(t, a, "musicbrainz")
	if a.MetaDBs["musicbrainz"].State(ctx, "last_sync") == "" || !a.catalogSkipped(ctx, "musicbrainz").IsZero() {
		t.Fatal("Start did not index it again")
	}

	// A skipped update waits a full interval before the schedule runs it again.
	old := strconv.FormatInt(time.Now().AddDate(0, 0, -30).Unix(), 10)
	_ = a.MetaDBs["musicbrainz"].SetState(ctx, "last_sync", old)
	_ = a.Repo.SetSetting(ctx, catalogKey("musicbrainz", "skipped"), strconv.FormatInt(time.Now().Unix(), 10))
	a.updateCatalogs(ctx)
	if a.catalogRunning("musicbrainz") {
		t.Fatal("the schedule ran a just skipped update")
	}
	_ = a.Repo.SetSetting(ctx, catalogKey("musicbrainz", "skipped"), old)
	a.updateCatalogs(ctx)
	if !a.catalogSkipped(ctx, "musicbrainz").IsZero() { // starting it clears the skip
		t.Fatalf("the schedule never runs a skipped update again (error %q)", a.Repo.Setting(ctx, catalogKey("musicbrainz", "error"), ""))
	}
	waitCatalog(t, a, "musicbrainz")

	backups := a.turnChan(true)
	backups <- struct{}{} // another catalog is backed up: this one waits
	if err := a.BackUpCatalog("musicbrainz"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for acts := a.CatalogActivity(ctx); len(acts) == 0 || acts[0].Task != catalogTaskBackingUp; acts = a.CatalogActivity(ctx) {
		if time.Now().After(deadline) {
			t.Fatalf("backup not started: %+v", acts)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := a.SkipCatalog("musicbrainz"); err == nil || !strings.Contains(err.Error(), "backing up") {
		t.Fatalf("skipped a backup: %v", err)
	}
	<-backups
	waitCatalog(t, a, "musicbrainz")
}
