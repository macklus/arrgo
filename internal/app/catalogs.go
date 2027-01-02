package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/macklus/arrgo/internal/catalog/metadb"
	"github.com/macklus/arrgo/internal/catalog/metanode"
	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/kit/load"
	"github.com/macklus/arrgo/internal/web"
	"github.com/macklus/arrgo/internal/web/views"
)

// Local catalogs: a normal instance can download a provider's complete catalog into its
// meta-<provider>.db (the same sources a metanode runs, without publishing packs), so
// titles resolve locally. The first indexing is started by hand; after that the catalog
// is kept current on the provider's schedule.

// catalogDef describes a provider of the Media providers tab.
type catalogDef struct {
	Provider string
	Label    string
	Kinds    []core.MediaKind
	About    string
	Download string        // what the first indexing downloads
	Disk     string        // estimated database size
	Every    time.Duration // how often an enabled catalog is updated
	NeedsKey bool          // the download needs the provider's API key
	// Prebuilt are the catalog options the published prebuilt catalog is built with
	// (nil = none is published: IMDb and TMDB do not allow redistributing their data).
	Prebuilt map[string]string
	// PrebuiltNote says what the prebuilt catalog holds and weighs.
	PrebuiltNote string
	// Live marks the local copy of a live provider (TVmaze, AniList): shown in that
	// provider's panel instead of a tile of its own, usable while the provider is connected
	// and its local copy turned on, and library scans do not wait for it.
	Live bool
}

var catalogDefs = []catalogDef{
	{Provider: "imdb", Label: "IMDb", Kinds: []core.MediaKind{core.KindMovie, core.KindTV},
		About:    "Every movie and series (about 1.3 million) with their episodes (about 9 million) and votes, from IMDb's public datasets, with TMDB ids from Wikidata. No key needed.",
		Download: "about 800 MB, read as it downloads (nothing is kept)", Disk: "about 3.2 GB for everything, plus 1.1 GB temporary during the import (much less with a minimum of votes)",
		Every: 24 * time.Hour},
	{Provider: "tmdb", Label: "TMDB", Kinds: []core.MediaKind{core.KindMovie, core.KindTV},
		About:    "Movies and series (about 1.3 million) with their full TMDB details: one API call per title, so the first indexing of everything takes about 10 hours. It continues where it stopped after a restart. Needs your own TMDB key.",
		Download: "the daily ID lists (30 MB) and one API call per title", Disk: "2 to 4 GB for everything",
		Every: 24 * time.Hour, NeedsKey: true},
	{Provider: "musicbrainz", Label: "MusicBrainz", Kinds: []core.MediaKind{core.KindMusic},
		About:    "Every release group (albums, EPs, singles… about 4 million) with its artists, from MusicBrainz' JSON dumps, published twice a week. No key needed.",
		Download: "about 1.2 GB, read as it downloads", Disk: "2 to 3 GB for everything",
		Every: 72 * time.Hour, Prebuilt: map[string]string{"albums_only": "false"}, PrebuiltNote: "every release group"},
	{Provider: "openlibrary", Label: "Open Library", Kinds: []core.MediaKind{core.KindBook},
		About:    "Every book (about 40 million works) with its authors, from Open Library's monthly dumps, then its daily changes. No key needed.",
		Download: "about 4.7 GB, read as it downloads", Disk: "15 to 25 GB for everything (2 to 4 GB with the cover filter)",
		Every: 24 * time.Hour, Prebuilt: map[string]string{"require_cover": "true"}, PrebuiltNote: "books with a cover"},
	{Provider: "tvmaze", Label: "TVmaze", Kinds: []core.MediaKind{core.KindTV}, Live: true,
		About:    "Every show TVmaze knows (about 90,000) with its ids, genres and popularity, read from its public show index. Searches are answered from it; episodes are still asked live.",
		Download: "about 400 pages of the show index (a few minutes)", Disk: "about 100 MB",
		Every: 24 * time.Hour},
	{Provider: "anilist", Label: "AniList", Kinds: []core.MediaKind{core.KindTV, core.KindMovie}, Live: true,
		About:    "Every anime AniList knows (about 20,000 series and films) with their romaji, English and native titles, MAL ids and popularity. Searches are answered from it; details are still asked live.",
		Download: "about 450 pages of 50 anime (about 16 minutes: AniList allows 30 calls a minute)", Disk: "about 60 MB",
		Every: 7 * 24 * time.Hour},
	{Provider: "libretro", Label: "Retro games", Kinds: []core.MediaKind{core.KindGame},
		About:    "Every cartridge and disc game of about 40 retro platforms (NES to PS3, arcade, home computers) from the No-Intro, Redump and FBNeo lists in libretro-database, with years, developers and genres, and the hashes that mark imported ROMs and discs as verified dumps. No key needed.",
		Download: "about 100 MB of game lists (a few minutes)", Disk: "about 200 MB",
		Every: 7 * 24 * time.Hour},
}

// Settings of the catalogs.
const (
	settingCatalogPrefix = "catalog."
)

func catalogKey(prov, name string) string { return settingCatalogPrefix + prov + "." + name }

// catalogRunner tracks the catalog syncs in progress.
type catalogRunner struct {
	mu       sync.Mutex
	running  map[string]time.Time
	phase    map[string]string             // what a running sync is doing, when it says
	progress map[string]metanode.Progress  // how far a running sync went
	turn     chan struct{}                 // held by the catalog indexing, updating or importing now: one at a time
	backups  chan struct{}                 // held by the catalog being backed up now: one at a time
	counts   map[string]catalogCount       // cached title counts (catalogItems)
	counting map[string]bool               // a count running in the background
	uploads  map[string]catalogUpload      // uploads to GitHub in progress
	task     map[string]string             // what a run does, for the pages: catalogTask*
	cancels  map[string]context.CancelFunc // stop a run (SkipCatalog)
	// uploadAfter: "Upload now" was pressed while the catalog was being backed up; the run
	// uploads that backup when it ends.
	uploadAfter map[string]bool
}

// takeUploadAfter reports and clears an upload asked during the catalog's backup.
func (a *App) takeUploadAfter(prov string) bool {
	a.catalogs.mu.Lock()
	defer a.catalogs.mu.Unlock()
	asked := a.catalogs.uploadAfter[prov]
	delete(a.catalogs.uploadAfter, prov)
	return asked
}

// SkipCatalog stops the indexing or update of a catalog, running or waiting its turn, and
// remembers it: a first indexing is not started again by itself (at start-up) and an update
// waits for the next scheduled one after a full interval. Start (Update now) runs it again.
// What was stored so far is kept: an interrupted TMDB indexing continues from there.
func (a *App) SkipCatalog(prov string) error {
	a.catalogs.mu.Lock()
	cancel, ok := a.catalogs.cancels[prov]
	task := a.catalogs.task[prov]
	a.catalogs.mu.Unlock()
	if !ok {
		return errors.New("it is not running")
	}
	if task != catalogTaskIndexing && task != catalogTaskUpdating {
		return errors.New("only an indexing or an update can be skipped, not " + ifEmpty(task, "this run"))
	}
	_ = a.Repo.SetSetting(context.Background(), catalogKey(prov, "skipped"), strconv.FormatInt(time.Now().Unix(), 10))
	a.Log.Info("catalog run skipped", "provider", prov, "task", task)
	cancel()
	return nil
}

func ifEmpty(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

// catalogSkipped is when an admin last skipped a catalog's run (zero = not skipped since its
// last start).
func (a *App) catalogSkipped(ctx context.Context, prov string) time.Time {
	at, _ := strconv.ParseInt(a.Repo.Setting(ctx, catalogKey(prov, "skipped"), ""), 10, 64)
	if at == 0 {
		return time.Time{}
	}
	return time.Unix(at, 0)
}

// What a catalog run is doing, as the home page names it.
const (
	catalogTaskIndexing  = "indexing"
	catalogTaskUpdating  = "updating"
	catalogTaskImporting = "importing"
	catalogTaskBackingUp = "backing up"
	catalogTaskUploading = "uploading to GitHub"
)

func (a *App) setCatalogTask(prov, task string) {
	a.catalogs.mu.Lock()
	defer a.catalogs.mu.Unlock()
	if a.catalogs.task == nil {
		a.catalogs.task = map[string]string{}
	}
	if task == "" {
		delete(a.catalogs.task, prov)
	} else {
		a.catalogs.task[prov] = task
	}
}

// The phases of a catalog waiting for its turn.
const (
	catalogWaiting       = "Waiting for another catalog to finish"
	catalogWaitingBackup = "Waiting for another backup to finish"
)

// turnChan is the turn of the indexing runs (indexing, updating, importing) or of the backups.
func (a *App) turnChan(backup bool) chan struct{} {
	a.catalogs.mu.Lock()
	defer a.catalogs.mu.Unlock()
	if backup {
		if a.catalogs.backups == nil {
			a.catalogs.backups = make(chan struct{}, 1)
		}
		return a.catalogs.backups
	}
	if a.catalogs.turn == nil {
		a.catalogs.turn = make(chan struct{}, 1)
	}
	return a.catalogs.turn
}

// catalogTurn waits until no other catalog is indexing (backup false), or being backed up
// (backup true), so that several catalogs started at once (the setup, autostart, the debug
// mode turned off) do not load the machine together. The two turns are apart: a catalog is
// backed up while another one indexes (one catalog never runs twice at once: startCatalog).
// ok is false when ctx ended first.
func (a *App) catalogTurn(ctx context.Context, prov string, backup bool) (release func(), ok bool) {
	turn := a.turnChan(backup)
	release = func() { <-turn }
	select {
	case turn <- struct{}{}:
		return release, true
	default:
	}
	waiting := catalogWaiting
	if backup {
		waiting = catalogWaitingBackup
	}
	a.setCatalogPhase(prov, waiting)
	select {
	case turn <- struct{}{}:
		a.setCatalogPhase(prov, "")
		return release, true
	case <-ctx.Done():
		return nil, false
	}
}

func (a *App) setCatalogProgress(prov string, p metanode.Progress) {
	a.catalogs.mu.Lock()
	defer a.catalogs.mu.Unlock()
	if a.catalogs.progress == nil {
		a.catalogs.progress = map[string]metanode.Progress{}
	}
	a.catalogs.progress[prov] = p
}

func (a *App) setCatalogPhase(prov, phase string) {
	a.catalogs.mu.Lock()
	defer a.catalogs.mu.Unlock()
	if a.catalogs.phase == nil {
		a.catalogs.phase = map[string]string{}
	}
	if phase == "" {
		delete(a.catalogs.phase, prov)
		delete(a.catalogs.progress, prov)
	} else {
		a.catalogs.phase[prov] = phase
	}
}

func catalogDefOf(prov string) (catalogDef, bool) {
	for _, d := range catalogDefs {
		if d.Provider == prov {
			return d, true
		}
	}
	return catalogDef{}, false
}

// CatalogEnabled reports whether the local catalog of a provider is enabled. A live
// provider's local copy is on while the provider is connected, unless turned off.
func (a *App) CatalogEnabled(prov string) bool {
	v := a.Repo.Setting(context.Background(), catalogKey(prov, "enabled"), "")
	d, ok := catalogDefOf(prov)
	// Every catalog, also the local copy of a live provider, is indexed only once the admin
	// turns it on: nothing downloads or indexes by itself.
	if ok && d.Live {
		ld, ok := liveDefOf(prov)
		return ok && v == "true" && a.liveOn(ld)()
	}
	return v == "true"
}

// catalogSource builds the source of a provider with the catalog options set in the web
// (defaults from config.yaml).
func (a *App) catalogSource(prov string) metanode.Source {
	ctx := context.Background()
	src := a.metaSource(prov, a.OpenLibrary)
	num := func(name string, def int) int {
		if n, err := strconv.Atoi(a.Repo.Setting(ctx, catalogKey(prov, name), "")); err == nil && n >= 0 {
			return n
		}
		return def
	}
	cc := a.Cfg.Catalog
	switch s := src.(type) {
	case *metanode.IMDbSource:
		s.MinVotes, s.MaxItems = num("min_votes", cc.IMDbMinVotes), 0
		s.Language = a.imdbAkasLanguage(ctx)
	case *metanode.TMDBSource:
		s.MinPopularity, s.MaxItems = cc.TMDBMinPopularity, 0
		if v, err := strconv.ParseFloat(a.Repo.Setting(ctx, catalogKey(prov, "min_popularity"), ""), 64); err == nil && v >= 0 {
			s.MinPopularity = v
		}
	case *metanode.MusicBrainzSource:
		s.Types, s.MaxItems = nil, 0
		if cc.MusicBrainzTypes != "" {
			s.Types = strings.Split(cc.MusicBrainzTypes, ",")
		}
		switch a.Repo.Setting(ctx, catalogKey(prov, "albums_only"), "") {
		case "true":
			s.Types = []string{"Album", "EP"}
		case "false":
			s.Types = nil
		}
	case *metanode.OpenLibrarySource:
		s.RequireCover, s.MaxItems = cc.OpenLibraryRequireCover, 0
		if v := a.Repo.Setting(ctx, catalogKey(prov, "require_cover"), ""); v != "" {
			s.RequireCover = v == "true"
		}
	}
	return src
}

// StartCatalog runs a sync of a provider's catalog in the background, asked by an admin:
// the first full indexing, or an update. It fails when one is already running or the
// catalog is off. With a GitHub repository connected the catalog is updated from there; only
// when the repository holds nothing of it is it synced from the provider.
func (a *App) StartCatalog(prov string) error { return a.startCatalog(prov, catalogRun{manual: true}) }

// startCatalogAuto is StartCatalog for the runs arrgo starts by itself (start-up, the debug
// mode turned off): with a GitHub repository connected they never sync from the provider.
func (a *App) startCatalogAuto(prov string) error { return a.startCatalog(prov, catalogRun{}) }

// StartCatalogPrebuilt downloads the provider's prebuilt catalog in the background and
// installs it, then the catalog updates itself as usual. When the download fails the
// provider's dumps are indexed instead.
func (a *App) StartCatalogPrebuilt(prov string) error {
	if d, ok := catalogDefOf(prov); !ok || d.Prebuilt == nil || a.Cfg.Catalog.PrebuiltURL == "" {
		return errors.New("no prebuilt catalog is published for this provider")
	}
	return a.startCatalog(prov, catalogRun{prebuilt: true, manual: true})
}

// startCatalogPrebuiltAuto is StartCatalogPrebuilt for the runs arrgo starts by itself.
func (a *App) startCatalogPrebuiltAuto(prov string) error {
	if d, ok := catalogDefOf(prov); !ok || d.Prebuilt == nil || a.Cfg.Catalog.PrebuiltURL == "" {
		return errors.New("no prebuilt catalog is published for this provider")
	}
	return a.startCatalog(prov, catalogRun{prebuilt: true})
}

// catalogRun is what a catalog run does: a sync (the default), first installing the prebuilt
// catalog or a local backup, or only a backup.
type catalogRun struct {
	prebuilt bool   // install the prebuilt catalog first
	restore  string // install this local backup first (its folder name)
	remote   string // install this GitHub release first (its tag)
	// github: update it from the connected GitHub repository. When the repository holds
	// nothing of it, it is synced from the provider only when manual: arrgo never indexes by
	// itself while a repository is connected (the nightly update only downloads).
	github bool
	manual bool // asked by an admin for this catalog (Start, Update now, the setup)
	backup bool // only write a backup, no sync
	upload bool // with backup: upload it to GitHub afterwards
}

func (a *App) startCatalog(prov string, run catalogRun) error {
	def, ok := catalogDefOf(prov)
	if !ok || a.MetaDBs[prov] == nil {
		return fmt.Errorf("unknown provider %q", prov)
	}
	prebuilt := run.prebuilt
	if !run.backup && run.restore == "" && run.remote == "" && a.githubMode(context.Background()) &&
		a.Repo.DebugLimit(context.Background()) == 0 {
		// The catalogs come from GitHub: the instance indexes only what is not there.
		run.github = true
	}
	switch {
	case run.backup:
		if a.MetaDBs[prov].State(context.Background(), "last_sync") == "" {
			return errors.New("the catalog has not finished its first indexing: there is nothing to back up yet")
		}
	case run.restore != "" || run.remote != "":
		// Importing does not need the catalog on, nor its key: nothing is asked to the provider.
	case !a.CatalogEnabled(prov):
		return errors.New("enable the catalog first")
	}
	importing := run.restore != "" || run.remote != ""
	if def.NeedsKey && !run.backup && !importing && !run.github {
		if _, src := a.tmdbKey(); src != TMDBKeySettings && src != TMDBKeyConfig {
			return errors.New("the TMDB catalog needs your own TMDB key (the shared key is not for bulk downloads)")
		}
	}
	a.catalogs.mu.Lock()
	if a.catalogs.running == nil {
		a.catalogs.running = map[string]time.Time{}
	}
	if _, busy := a.catalogs.running[prov]; busy {
		a.catalogs.mu.Unlock()
		return errors.New("it is already running")
	}
	a.catalogs.running[prov] = time.Now()
	parent := a.ctx
	if parent == nil {
		parent = context.Background()
	}
	runCtx, cancelRun := context.WithCancel(parent)
	if a.catalogs.cancels == nil {
		a.catalogs.cancels = map[string]context.CancelFunc{}
	}
	a.catalogs.cancels[prov] = cancelRun
	a.catalogs.mu.Unlock()
	if !run.backup {
		// Started again (by hand, or by the schedule once the skip is old enough).
		_ = a.Repo.SetSetting(context.Background(), catalogKey(prov, "skipped"), "")
	}
	switch {
	case run.backup:
		a.setCatalogTask(prov, catalogTaskBackingUp)
	case importing || run.github:
		a.setCatalogTask(prov, catalogTaskImporting)
	case a.MetaDBs[prov].State(context.Background(), "last_sync") == "":
		a.setCatalogTask(prov, catalogTaskIndexing)
	default:
		a.setCatalogTask(prov, catalogTaskUpdating)
	}
	if db := a.MetaDBs[prov]; !run.backup && !importing && db.State(context.Background(), "last_sync") == "" {
		// Remembered so a first indexing cut by a restart starts again the same way.
		_ = a.Repo.SetSetting(context.Background(), catalogKey(prov, "first"), firstMethod(prebuilt))
	}
	if a.Repo.DebugLimit(context.Background()) > 0 {
		prebuilt = false // the debug mode indexes a few titles from the provider itself
	}
	go func() {
		defer cancelRun()
		ctx := runCtx
		// Asked at every record: turning the debug mode on stops a sync already running.
		ctx = metanode.WithLimit(ctx, func() int { return a.Repo.DebugLimit(context.Background()) })
		ctx = metanode.WithProgress(ctx, func(p metanode.Progress) { a.setCatalogProgress(prov, p) })
		ctx = load.With(ctx, a.Load) // each batch of titles waits while the machine is busy
		defer func() {
			a.catalogs.mu.Lock()
			delete(a.catalogs.running, prov)
			delete(a.catalogs.task, prov)
			delete(a.catalogs.cancels, prov)
			a.catalogs.mu.Unlock()
			// Counted after the run, in the background: no page waits for it (a big
			// catalog's count reads millions of rows) and the run is not shown meanwhile.
			if parent.Err() == nil {
				go a.countCatalog(context.WithoutCancel(parent), prov)
			}
			// An upload asked during a backup this run did not upload itself (its automatic
			// backup after an update, or asked as the backup ended): done now.
			if parent.Err() == nil && a.takeUploadAfter(prov) && !a.uploadRunning(prov) {
				if err := a.UploadCatalog(prov); err != nil {
					a.setCatalogGitHubResult(prov, "Not uploaded: "+err.Error())
				}
			}
			// The library folders a scan postponed for this catalog are scanned now (a
			// failed or skipped first indexing ends the wait too, as in the setup).
			if a.Scanner != nil && parent.Err() == nil {
				go a.Scanner.ScanPostponed(parent)
			}
		}()
		defer a.setCatalogPhase(prov, "")
		if run.backup {
			// backUpCatalog takes the backups' turn: it does not wait for other catalogs' indexing.
			final, err := a.backUpCatalog(ctx, def)
			if err != nil && ctx.Err() == nil {
				a.Log.Warn("catalog backup failed", "provider", prov, "err", err)
				a.setCatalogBackupResult(prov, "Backup failed: "+err.Error())
			}
			upload := a.takeUploadAfter(prov) || run.upload
			if err != nil && upload && ctx.Err() == nil {
				a.setCatalogGitHubResult(prov, "Not uploaded: the backup failed.")
			}
			if err == nil && upload {
				if err := a.startUpload(prov, filepath.Base(final)); err != nil {
					a.setCatalogGitHubResult(prov, "Not uploaded: "+err.Error())
				}
			}
			return
		}
		release, ok := a.catalogTurn(ctx, prov, false)
		if !ok {
			return // stopped by a shutdown: it starts again with arrgo
		}
		released := false
		releaseTurn := func() {
			if !released {
				released = true
				release()
			}
		}
		defer releaseTurn()
		if run.github {
			err := a.updateFromGitHub(ctx, def)
			switch {
			case err == nil:
				return
			case ctx.Err() != nil:
				return // stopped by a shutdown: the next night (or Update now) goes on
			case !errors.Is(err, errNotInGitHub):
				a.Log.Warn("catalog not updated from github", "provider", prov, "err", err)
				a.setCatalogGitHubResult(prov, "Update from GitHub failed: "+err.Error())
				return
			case !run.manual:
				// Not in the repository: nothing to download, and nothing is indexed by itself.
				a.setCatalogGitHubResult(prov, "Checked GitHub "+time.Now().Format("2 Jan 2006 15:04")+
					": not in the repository, so it was not updated. Upload it from an instance that has it, or use Update now to sync it from the provider.")
				return
			}
			// Not in the repository: kept from the provider, as without GitHub.
			if def.NeedsKey {
				if _, src := a.tmdbKey(); src != TMDBKeySettings && src != TMDBKeyConfig {
					a.setCatalogGitHubResult(prov, "Not in GitHub, and indexing it needs your own TMDB key: upload it once from an instance that has it.")
					return
				}
			}
			a.Log.Info("catalog not in the github repository: synced from the provider", "provider", prov)
			a.setCatalogPhase(prov, "")
			if a.MetaDBs[prov].State(ctx, "last_sync") == "" {
				a.setCatalogTask(prov, catalogTaskIndexing)
			} else {
				a.setCatalogTask(prov, catalogTaskUpdating)
			}
		}
		if importing {
			var err error
			if run.restore != "" {
				err = a.restoreCatalog(ctx, def, run.restore)
			} else {
				var from string
				if from, err = a.restoreRemoteCatalog(ctx, def, run.remote); err == nil {
					a.finishImport(ctx, prov, from)
				}
			}
			switch {
			case err != nil && ctx.Err() != nil:
				return // stopped by a shutdown
			case err != nil && run.remote != "" && a.indexInsteadOfImport(def):
				// An enabled catalog with nothing indexed (the setup started nothing else for
				// it while the import ran) is indexed from the provider, as without the import.
				a.Log.Warn("catalog not imported from github: indexing it from the provider instead", "provider", prov, "err", err)
				a.setCatalogBackupResult(prov, "Import from GitHub failed: "+err.Error()+"; indexing from the provider instead.")
				a.setCatalogPhase(prov, "")
				prebuilt = def.Prebuilt != nil && a.Cfg.Catalog.PrebuiltURL != "" && a.Repo.DebugLimit(ctx) == 0
				// Remembered so a first indexing cut by a restart starts again the same way.
				_ = a.Repo.SetSetting(context.WithoutCancel(ctx), catalogKey(prov, "first"), firstMethod(prebuilt))
			case err != nil:
				a.Log.Warn("catalog backup not restored", "provider", prov, "err", err)
				a.setCatalogBackupResult(prov, "Restore failed: "+err.Error())
				return
			default:
				// The imported catalog is used as it is: no update right after it (re-reading
				// the provider's dumps and removing what it no longer has takes long and loads
				// the machine). Its next scheduled update waits a full interval from now.
				a.setCatalogPhase(prov, "")
				_ = a.Repo.SetSetting(context.WithoutCancel(ctx), catalogKey(prov, "imported"), strconv.FormatInt(time.Now().Unix(), 10))
				return
			}
		}
		if importing || prebuilt {
			// The import failed and the catalog is indexed instead.
			if a.MetaDBs[prov].State(ctx, "last_sync") == "" {
				a.setCatalogTask(prov, catalogTaskIndexing)
			} else {
				a.setCatalogTask(prov, catalogTaskUpdating)
			}
		}
		if prebuilt {
			err := a.installPrebuilt(ctx, def)
			if err == nil {
				_ = a.Repo.SetSetting(context.WithoutCancel(ctx), catalogKey(prov, "error"), "")
				return
			}
			if ctx.Err() != nil {
				a.Log.Info("prebuilt catalog download stopped: it starts again with arrgo", "provider", prov)
				return
			}
			a.Log.Warn("prebuilt catalog not installed: indexing the provider's dumps instead", "provider", prov, "err", err)
			a.setCatalogPhase(prov, "")
		}
		a.Log.Info("catalog sync started", "provider", prov)
		n := &metanode.Node{Source: a.catalogSource(prov), DB: a.MetaDBs[prov], Log: a.Log}
		err := n.Sync(ctx)
		if err != nil && ctx.Err() != nil {
			return // stopped by a shutdown, not an error: it starts again with arrgo
		}
		msg := ""
		if err != nil {
			msg = err.Error()
			a.Log.Warn("catalog sync failed", "provider", prov, "err", err)
		}
		_ = a.Repo.SetSetting(context.WithoutCancel(ctx), catalogKey(prov, "error"), msg)
		if err == nil {
			// The next catalog indexes meanwhile: the backups have a turn of their own.
			releaseTurn()
			a.autoBackUpCatalog(ctx, def)
		}
	}()
	return nil
}

// indexInsteadOfImport says a catalog whose import failed is indexed from the provider: it is
// on, has never been indexed, and can be (its TMDB key, when it needs one).
func (a *App) indexInsteadOfImport(def catalogDef) bool {
	if a.MetaDBs[def.Provider].State(context.Background(), "last_sync") != "" || !a.CatalogEnabled(def.Provider) {
		return false
	}
	if def.NeedsKey {
		if _, src := a.tmdbKey(); src != TMDBKeySettings && src != TMDBKeyConfig {
			return false
		}
	}
	return true
}

func firstMethod(prebuilt bool) string {
	if prebuilt {
		return "prebuilt"
	}
	return "index"
}

// resumeCatalogs runs at start-up, before the first library scan. The catalogs listed in
// catalog.autostart are enabled, unless an admin turned them off, and their first indexing is
// set to use the prebuilt catalog when one is published. Then every enabled catalog whose
// first indexing was started but never finished (a restart, or autostart) starts it again.
func (a *App) resumeCatalogs(ctx context.Context) {
	for _, prov := range strings.Split(a.Cfg.Catalog.Autostart, ",") {
		prov = strings.ToLower(strings.TrimSpace(prov))
		if prov == "" {
			continue
		}
		def, ok := catalogDefOf(prov)
		if !ok || a.MetaDBs[prov] == nil {
			a.Log.Warn("catalog.autostart: unknown provider", "provider", prov)
			continue
		}
		if a.Repo.Setting(ctx, catalogKey(prov, "enabled"), "") != "" {
			continue // the admin already chose
		}
		_ = a.Repo.SetSetting(ctx, catalogKey(prov, "enabled"), "true")
		if a.Repo.Setting(ctx, catalogKey(prov, "first"), "") == "" {
			_ = a.Repo.SetSetting(ctx, catalogKey(prov, "first"), firstMethod(def.Prebuilt != nil && a.Cfg.Catalog.PrebuiltURL != ""))
		}
		a.Log.Info("catalog enabled by catalog.autostart", "provider", prov)
	}
	for _, d := range catalogDefs {
		db := a.MetaDBs[d.Provider]
		first := a.Repo.Setting(ctx, catalogKey(d.Provider, "first"), "")
		if db == nil || first == "" || !a.CatalogEnabled(d.Provider) || db.State(ctx, "last_sync") != "" ||
			a.Repo.Setting(ctx, catalogKey(d.Provider, "error"), "") != "" || a.catalogRunning(d.Provider) ||
			!a.catalogSkipped(ctx, d.Provider).IsZero() {
			continue // skipped by an admin: started again by hand
		}
		start := a.startCatalogAuto
		if first == "prebuilt" && d.Prebuilt != nil && a.Cfg.Catalog.PrebuiltURL != "" {
			start = a.startCatalogPrebuiltAuto
		}
		if err := start(d.Provider); err != nil {
			a.Log.Warn("catalog first indexing not started", "provider", d.Provider, "err", err)
			continue
		}
		a.Log.Info("catalog first indexing started at start-up", "provider", d.Provider, "method", first)
	}
}

// ReindexLimitedCatalogs indexes again from scratch, in the background, the enabled catalogs
// the debug mode cut to a few titles, once the debug mode is off: their next update would
// only bring the provider's changes since then. The prebuilt catalog is used when the first
// indexing would have used it. It runs when the debug mode is turned off and at start-up.
func (a *App) ReindexLimitedCatalogs(ctx context.Context) {
	if a.Repo.DebugLimit(ctx) > 0 {
		return
	}
	for _, d := range catalogDefs {
		db := a.MetaDBs[d.Provider]
		if db == nil || !a.CatalogEnabled(d.Provider) || db.State(ctx, metanode.StateLimited) != "true" || a.catalogRunning(d.Provider) {
			continue
		}
		if err := db.SetState(ctx, "last_sync", ""); err != nil {
			a.Log.Warn("catalog not indexed again", "provider", d.Provider, "err", err)
			continue
		}
		_ = db.SetState(ctx, metanode.StateLimited, "")
		_ = a.Repo.SetSetting(ctx, catalogKey(d.Provider, "error"), "")
		start := a.startCatalogAuto
		if a.Repo.Setting(ctx, catalogKey(d.Provider, "first"), "") == "prebuilt" && d.Prebuilt != nil && a.Cfg.Catalog.PrebuiltURL != "" {
			start = a.startCatalogPrebuiltAuto
		}
		if err := start(d.Provider); err != nil {
			a.Log.Warn("catalog not indexed again", "provider", d.Provider, "err", err)
			continue
		}
		a.Log.Info("catalog cut by the debug mode indexed again", "provider", d.Provider)
	}
}

func (a *App) catalogRunning(prov string) bool {
	a.catalogs.mu.Lock()
	defer a.catalogs.mu.Unlock()
	_, ok := a.catalogs.running[prov]
	return ok
}

// updateCatalogs updates the enabled catalogs that finished their first indexing and whose
// refresh interval passed. It runs on the background cycle.
func (a *App) updateCatalogs(ctx context.Context) {
	if a.githubMode(ctx) {
		return // the catalogs come from GitHub: updated every night (nightlyGitHub)
	}
	{
		for _, d := range catalogDefs {
			db := a.MetaDBs[d.Provider]
			if db == nil || !a.CatalogEnabled(d.Provider) {
				continue
			}
			last, _ := strconv.ParseInt(db.State(ctx, "last_sync"), 10, 64)
			// An imported catalog waits a full interval from its import, not from the
			// backup's last update: importing it is not followed by an update.
			imported, _ := strconv.ParseInt(a.Repo.Setting(ctx, catalogKey(d.Provider, "imported"), ""), 10, 64)
			skipped := a.catalogSkipped(ctx, d.Provider)
			if last > 0 && time.Since(time.Unix(max(last, imported), 0)) >= d.Every && a.Repo.Setting(ctx, catalogKey(d.Provider, "error"), "") == "" &&
				(skipped.IsZero() || time.Since(skipped) >= d.Every) {
				_ = a.startCatalogAuto(d.Provider)
			}
		}
	}
}

// CatalogFirstIndexing reports whether a local catalog covering kind is running its first
// indexing (an update of an indexed catalog does not count).
func (a *App) CatalogFirstIndexing(kind core.MediaKind) bool {
	a.catalogs.mu.Lock()
	running := make([]string, 0, len(a.catalogs.running))
	for p := range a.catalogs.running {
		running = append(running, p)
	}
	a.catalogs.mu.Unlock()
	for _, prov := range running {
		for _, d := range catalogDefs {
			if d.Provider != prov || d.Live || !slices.Contains(d.Kinds, kind) {
				continue
			}
			if db := a.MetaDBs[prov]; db != nil && db.State(context.Background(), "last_sync") == "" {
				return true
			}
		}
	}
	return false
}

// catalogWaitEvery is how often waitCatalogs checks the catalogs.
var catalogWaitEvery = 15 * time.Second

// waitCatalogs blocks while a catalog covering kind does its first indexing. It returns
// false when ctx ends first.
func (a *App) waitCatalogs(ctx context.Context, kind core.MediaKind) bool {
	logged := false
	for a.CatalogFirstIndexing(kind) {
		if !logged {
			a.Log.Info("library scan waits for the catalog's first indexing", "kind", kind)
			logged = true
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(catalogWaitEvery):
		}
	}
	return ctx.Err() == nil
}

// catalogSnapshot is the state of the running syncs, copied under the lock.
type catalogSnapshot struct {
	running  map[string]time.Time
	phase    map[string]string
	progress map[string]metanode.Progress
	task     map[string]string
}

func (a *App) catalogSnapshot() catalogSnapshot {
	a.catalogs.mu.Lock()
	defer a.catalogs.mu.Unlock()
	snap := catalogSnapshot{running: map[string]time.Time{}, phase: map[string]string{}, progress: map[string]metanode.Progress{}, task: map[string]string{}}
	for k, v := range a.catalogs.task {
		snap.task[k] = v
	}
	for k, v := range a.catalogs.running {
		snap.running[k] = v
	}
	for k, v := range a.catalogs.progress {
		snap.progress[k] = v
	}
	for k, v := range a.catalogs.phase {
		snap.phase[k] = v
	}
	return snap
}

// catalogCountTTL is how long the title count of a running catalog is reused: counting a big
// catalog (IMDb, Open Library) reads millions of rows.
const catalogCountTTL = 30 * time.Second

type catalogCount struct {
	n        int
	lastSync string
	at       time.Time
}

// catalogItems is the number of titles of a catalog for the pages, without making them wait
// for a count of millions of rows: the count kept since the last one (in memory, and in the
// catalog's meta_state for the next start), refreshed in the background while the catalog
// runs (every catalogCountTTL) and at the end of each run. Only a catalog never counted
// (the first start after an upgrade) is counted while the page waits, once.
func (a *App) catalogItems(ctx context.Context, prov string, db *metadb.DB, lastSync string, running bool) int {
	a.catalogs.mu.Lock()
	c, ok := a.catalogs.counts[prov]
	a.catalogs.mu.Unlock()
	if ok && c.lastSync == lastSync && (!running || time.Since(c.at) < catalogCountTTL) {
		return c.n
	}
	stored, err := strconv.Atoi(db.State(ctx, "items"))
	known := err == nil
	if known && !running && db.State(ctx, "items_sync") == lastSync {
		a.setCatalogCount(prov, stored, lastSync)
		return stored
	}
	if running || known {
		// A count that may be outdated now, a fresh one soon.
		go a.countCatalog(context.WithoutCancel(ctx), prov)
		if ok {
			return c.n
		}
		return stored
	}
	return a.countCatalog(ctx, prov)
}

// countCatalog counts a catalog's titles and keeps the count, unless another count of it is
// running (then the last count is returned).
func (a *App) countCatalog(ctx context.Context, prov string) int {
	db := a.MetaDBs[prov]
	a.catalogs.mu.Lock()
	if a.catalogs.counting == nil {
		a.catalogs.counting = map[string]bool{}
	}
	if a.catalogs.counting[prov] {
		n := a.catalogs.counts[prov].n
		a.catalogs.mu.Unlock()
		return n
	}
	a.catalogs.counting[prov] = true
	a.catalogs.mu.Unlock()
	defer func() {
		a.catalogs.mu.Lock()
		delete(a.catalogs.counting, prov)
		a.catalogs.mu.Unlock()
	}()
	lastSync := db.State(ctx, "last_sync")
	n := 0
	for _, k := range db.Count(ctx) {
		n += k
	}
	if ctx.Err() != nil {
		return n
	}
	a.setCatalogCount(prov, n, lastSync)
	_ = db.SetState(ctx, "items", strconv.Itoa(n))
	_ = db.SetState(ctx, "items_sync", lastSync)
	return n
}

func (a *App) setCatalogCount(prov string, n int, lastSync string) {
	a.catalogs.mu.Lock()
	defer a.catalogs.mu.Unlock()
	if a.catalogs.counts == nil {
		a.catalogs.counts = map[string]catalogCount{}
	}
	a.catalogs.counts[prov] = catalogCount{n: n, lastSync: lastSync, at: time.Now()}
}

// imdbAkasLanguage is the language whose titles the IMDb catalog adds ("" = none): the
// library language, unless it is English or the option is off.
func (a *App) imdbAkasLanguage(ctx context.Context) string {
	lang := a.Repo.Setting(ctx, web.SettingLanguage, "")
	prefix, _, _ := strings.Cut(lang, "-")
	if lang == "" || strings.EqualFold(prefix, "en") || a.Repo.Setting(ctx, catalogKey("imdb", "akas"), "true") == "false" {
		return ""
	}
	return lang
}

// catalogView describes one catalog for the web pages.
func (a *App) catalogView(ctx context.Context, d catalogDef, snap catalogSnapshot) views.Catalog {
	c := views.Catalog{Provider: d.Provider, Label: d.Label, About: d.About, Download: d.Download, Disk: d.Disk,
		NeedsKey: d.NeedsKey, Live: d.Live, Enabled: a.CatalogEnabled(d.Provider), Error: a.Repo.Setting(ctx, catalogKey(d.Provider, "error"), ""),
		Skipped: a.catalogSkipped(ctx, d.Provider)}
	var kinds []string
	for _, k := range d.Kinds {
		kinds = append(kinds, string(k))
	}
	c.Kinds = strings.Join(kinds, ", ")
	if since, ok := snap.running[d.Provider]; ok {
		c.Running, c.Since, c.Phase, c.Task = true, since, snap.phase[d.Provider], snap.task[d.Provider]
		c.Waiting = c.Phase == catalogWaiting || c.Phase == catalogWaitingBackup
		if why, _ := a.Load.Paused(); why != "" && !c.Waiting {
			c.Phase = "Paused while the machine is busy (" + why + ")"
		}
		if p, ok := snap.progress[d.Provider]; ok {
			c.Fraction, c.Read, c.Step = p.Fraction(), p.Done, p.Step
			if p.Stages > 1 {
				c.Stage = fmt.Sprintf("Step %d of %d: %s", p.Stage, p.Stages, p.Label)
			} else {
				c.Stage = p.Label
			}
		} else {
			c.Fraction = -1
		}
	}
	if d.Prebuilt != nil && a.Cfg.Catalog.PrebuiltURL != "" {
		c.Prebuilt, c.PrebuiltNote = true, d.PrebuiltNote
	}
	if db := a.MetaDBs[d.Provider]; db != nil {
		lastSync := db.State(ctx, "last_sync")
		if last, _ := strconv.ParseInt(lastSync, 10, 64); last > 0 {
			c.LastSync = time.Unix(last, 0)
		}
		c.Items = a.catalogItems(ctx, d.Provider, db, lastSync, c.Running)
		c.Limited = db.State(ctx, metanode.StateLimited) == "true"
	}
	if st, err := os.Stat(a.Cfg.MetaPath(d.Provider)); err == nil {
		c.SizeBytes = st.Size()
	}
	switch d.Provider {
	case "imdb":
		c.Options = []views.CatalogOption{{Name: "min_votes", Label: "Minimum IMDb votes", Type: "number",
			Value: a.Repo.Setting(ctx, catalogKey(d.Provider, "min_votes"), strconv.Itoa(a.Cfg.Catalog.IMDbMinVotes)),
			Help:  "Titles with fewer votes are left out. 1 keeps almost everything; 1000 only well-known titles."},
			{Name: "akas", Label: "Titles in the library language", Type: "checkbox",
				Value: strconv.FormatBool(a.Repo.Setting(ctx, catalogKey(d.Provider, "akas"), "true") != "false"),
				Help:  "Adds each title's name in the library language (IMDb's title.akas, about 450 MB more to download): releases named in it, like \"El arca\" for The Ark, are then identified. Only with a library language other than English."}}
	case "tmdb":
		c.Options = []views.CatalogOption{{Name: "min_popularity", Label: "Minimum TMDB popularity", Type: "number",
			Value: a.Repo.Setting(ctx, catalogKey(d.Provider, "min_popularity"), fmt.Sprint(a.Cfg.Metanode.TMDB.MinPopularity)),
			Help:  "Each title costs one API call: a lower value downloads many more titles."}}
	case "openlibrary":
		c.Options = []views.CatalogOption{{Name: "require_cover", Label: "Only books with a cover", Type: "checkbox",
			Value: a.Repo.Setting(ctx, catalogKey(d.Provider, "require_cover"), strconv.FormatBool(a.Cfg.Metanode.OpenLibrary.RequireCover)),
			Help:  "Open Library has about 40 million works; most without a cover are stubs. Off: much bigger database."}}
	}
	return c
}

// CatalogInfo is the Media providers tab.
func (a *App) CatalogInfo(ctx context.Context) views.Providers {
	out := views.Providers{FreeBytes: freeBytes(a.Cfg.MetaDir()), TMDBKeySource: func() string { _, s := a.tmdbKey(); return s }(),
		TMDBKeySet: a.Repo.Setting(ctx, SettingTMDBKey, "") != ""}
	snap := a.catalogSnapshot()
	var copies []views.Catalog
	for _, d := range catalogDefs {
		c := a.catalogView(ctx, d, snap)
		if d.Live {
			copies = append(copies, c) // shown in the live provider's panel
			continue
		}
		out.Catalogs = append(out.Catalogs, c)
	}
	out.Live = a.liveInfo(ctx, copies)
	return out
}

// CatalogActivity lists only the catalogs with a sync running or waiting its turn: what the
// home page shows, without looking at the idle ones.
func (a *App) CatalogActivity(ctx context.Context) []views.Catalog {
	snap := a.catalogSnapshot()
	var out []views.Catalog
	a.catalogs.mu.Lock()
	uploads := map[string]catalogUpload{}
	for k, v := range a.catalogs.uploads {
		uploads[k] = v
	}
	a.catalogs.mu.Unlock()
	for _, d := range catalogDefs {
		if _, ok := snap.running[d.Provider]; ok {
			out = append(out, a.catalogView(ctx, d, snap))
			continue
		}
		if u, ok := uploads[d.Provider]; ok { // shown as running on the home page
			c := a.catalogView(ctx, d, snap)
			c.Running, c.Since, c.Phase, c.Fraction, c.Task = true, u.since, u.phase, -1, catalogTaskUploading
			if u.total > 0 {
				c.Fraction = float64(u.done) / float64(u.total)
			}
			out = append(out, c)
		}
	}
	return out
}

// SaveCatalog stores the options of a provider's catalog and whether it is enabled.
func (a *App) SaveCatalog(ctx context.Context, prov string, enabled bool, opts map[string]string) error {
	for _, d := range catalogDefs {
		if d.Provider != prov {
			continue
		}
		for k, v := range opts {
			if err := a.Repo.SetSetting(ctx, catalogKey(prov, k), strings.TrimSpace(v)); err != nil {
				return err
			}
		}
		_ = a.Repo.SetSetting(ctx, catalogKey(prov, "error"), "")
		return a.Repo.SetSetting(ctx, catalogKey(prov, "enabled"), strconv.FormatBool(enabled))
	}
	return fmt.Errorf("unknown provider %q", prov)
}
