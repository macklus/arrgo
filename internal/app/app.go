// Package app wires every component together: databases, web server and background loops.
package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/macklus/arrgo/internal/catalog"
	"github.com/macklus/arrgo/internal/catalog/identify"
	"github.com/macklus/arrgo/internal/catalog/metadb"
	"github.com/macklus/arrgo/internal/catalog/metanode"
	"github.com/macklus/arrgo/internal/catalog/providers/musicbrainz"
	"github.com/macklus/arrgo/internal/catalog/providers/openlibrary"
	"github.com/macklus/arrgo/internal/catalog/providers/tmdb"
	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/download"
	"github.com/macklus/arrgo/internal/engine"
	"github.com/macklus/arrgo/internal/engine/probe"
	"github.com/macklus/arrgo/internal/engine/unpack"
	"github.com/macklus/arrgo/internal/indexer"
	"github.com/macklus/arrgo/internal/indexer/indexpack"
	"github.com/macklus/arrgo/internal/kit/config"
	"github.com/macklus/arrgo/internal/kit/events"
	"github.com/macklus/arrgo/internal/kit/fetch"
	"github.com/macklus/arrgo/internal/kit/health"
	"github.com/macklus/arrgo/internal/kit/load"
	"github.com/macklus/arrgo/internal/kit/pack"
	"github.com/macklus/arrgo/internal/kit/schedule"
	"github.com/macklus/arrgo/internal/library"
	"github.com/macklus/arrgo/internal/library/importlist"
	"github.com/macklus/arrgo/internal/media"
	"github.com/macklus/arrgo/internal/media/book"
	"github.com/macklus/arrgo/internal/media/game"
	"github.com/macklus/arrgo/internal/media/movie"
	"github.com/macklus/arrgo/internal/media/music"
	"github.com/macklus/arrgo/internal/media/naming"
	"github.com/macklus/arrgo/internal/media/tv"
	"github.com/macklus/arrgo/internal/notify"
	"github.com/macklus/arrgo/internal/notify/mediaserver"
	"github.com/macklus/arrgo/internal/registry"
	"github.com/macklus/arrgo/internal/source"
	"github.com/macklus/arrgo/internal/store"
	"github.com/macklus/arrgo/internal/telegram"
	"github.com/macklus/arrgo/internal/web"
	"github.com/macklus/arrgo/internal/web/views"

	"github.com/labstack/echo/v5"
)

// Settings keys edited from the web.
const (
	SettingMetaFeeds       = "meta_feeds" // metadata pack feed URLs, whitespace separated
	SettingTMDBKey         = "tmdb_api_key"
	SettingUnpackPasswords = "unpack_passwords" // whitespace separated archive passwords
)

// App is a running arrgo instance.
type App struct {
	calendarRun calendarRun // RefreshCalendar, shown on the home page while it runs

	Cfg     config.Config
	Log     *slog.Logger
	Version string

	AppDB   *store.DB
	IndexDB *store.DB
	CacheDB *store.DB

	Repo     store.App
	Index    store.Index
	Cache    store.Cache
	Events   *events.Hub
	Fetch    *fetch.Client
	Registry *registry.Registry
	TMDB     *tmdb.Client
	Meta     *catalog.Chain
	Kinds    media.Registry
	Indexer  *indexer.Manager
	Engine   *engine.Engine
	Batcher  *mediaserver.Batcher
	Scanner  *library.Scanner
	Notify   *notify.Dispatcher
	Health   *health.Checker
	// Telegram are the Telegram accounts (gotd); tests set Telegram.New to return fakes.
	Telegram *telegram.Accounts
	Packs    *indexpack.Service
	// MetaDBs are the meta-<provider>.db: metadata from packs (or maintained here in
	// metanode mode). MetaTMDB is MetaDBs["tmdb"].
	MetaDBs  map[string]*metadb.DB
	MetaTMDB *metadb.DB
	Nodes    []*metanode.Node
	Feeds    *metanode.Subscriber
	Lists    *importlist.Runner
	Identify *identify.Identifier
	Web      *web.Server

	OpenLibrary *openlibrary.Client
	ctx         context.Context // of Start: background work started from the web
	// Load pauses the background work while the machine is busy (config limits).
	Load     *load.Guard
	catalogs catalogRunner
	liveErrs liveErrors
	// brokenCatalogs are the meta DBs that did not open at start-up, moved aside (provider →
	// where); Start restores their newest backup.
	brokenCatalogs map[string]string
	// githubAPI is GitHub's API ("" = api.github.com; a fake in tests).
	githubAPI string
}

// New opens the databases and builds every component. Close releases them.
func New(ctx context.Context, cfg config.Config, log *slog.Logger, version string) (*App, error) {
	if err := cfg.EnsureDirs(); err != nil {
		return nil, err
	}
	a := &App{Cfg: cfg, Log: log, Version: version}
	a.Load = load.New(load.Limits{Enabled: cfg.Limits.Enabled, CPU: cfg.Limits.CPUPressure, IO: cfg.Limits.IOPressure,
		Memory: cfg.Limits.MemoryPressure, MinFreeMB: cfg.Limits.MinFreeMB}, log)
	var err error
	if a.AppDB, err = store.OpenMigrated(ctx, cfg.DBPath("app"), "app"); err != nil {
		return nil, err
	}
	if a.IndexDB, err = store.OpenMigrated(ctx, cfg.DBPath("index"), "index"); err != nil {
		a.Close()
		return nil, err
	}
	if a.CacheDB, err = store.OpenMigrated(ctx, cfg.DBPath("cache"), "cache"); err != nil {
		a.Close()
		return nil, err
	}
	a.Repo, a.Index, a.Cache = store.App{DB: a.AppDB}, store.Index{DB: a.IndexDB}, store.Cache{DB: a.CacheDB}
	if err := Seed(ctx, a.Repo, cfg); err != nil {
		a.Close()
		return nil, err
	}
	if err := a.LoadParseRules(ctx); err != nil {
		a.Close()
		return nil, err
	}
	a.Events = events.New()

	a.Fetch = &fetch.Client{Sessions: fetchSessions{a.Cache}}
	if b, err := fetch.NewBrowser(60); err == nil {
		a.Fetch.Plain = b
	} else {
		log.Warn("browser-fingerprint HTTP client unavailable, using the plain client", "err", err)
	}
	if cfg.Solver.URL != "" {
		a.Fetch.Solver = &fetch.Solver{URL: cfg.Solver.URL}
	}
	a.Registry = &registry.Registry{App: a.Repo, Fetch: a.Fetch, Log: log, ScriptDir: filepath.Join(cfg.ConfigDir, "scripts")}
	a.Telegram = &telegram.Accounts{Dir: filepath.Join(cfg.ConfigDir, "telegram"), Store: a.Repo, Log: log,
		List:  a.telegramAccounts,
		Creds: func() (int, string) { return cfg.Telegram.APIID, cfg.Telegram.APIHash }}
	if err := a.adoptTelegramSession(ctx); err != nil {
		log.Warn("telegram account", "err", err)
	}
	tools := filepath.Join(cfg.ConfigDir, "tools") // helper programs (yt-dlp) that override the image's
	a.Registry.SourceDeps = source.Deps{Fetch: a.Fetch, Log: log, Telegram: a.Telegram, Tools: tools,
		OnTelegramPack: func(ctx context.Context, ch telegram.Channel, m telegram.Message) {
			a.Packs.HandleChannelPack(ctx, ch, m)
		}}
	a.Registry.DownloadDeps = download.Deps{Fetch: a.Fetch, Log: log, DataDir: cfg.DataDir, Telegram: a.Telegram, Tools: tools}
	a.TMDB = &tmdb.Client{BaseURL: cfg.TMDB.URL, Cache: a.Cache, Key: func() string {
		k, _ := a.tmdbKey()
		return k
	}, Language: func() string { return a.Repo.Setting(context.Background(), web.SettingLanguage, "") }}
	a.MetaDBs = map[string]*metadb.DB{}
	for prov, kinds := range map[string][]core.MediaKind{"tmdb": {core.KindMovie, core.KindTV}, "imdb": {core.KindMovie, core.KindTV},
		"musicbrainz": {core.KindMusic}, "openlibrary": {core.KindBook},
		"tvmaze": {core.KindTV}, "anilist": {core.KindTV, core.KindMovie}, "libretro": {core.KindGame}} {
		if a.MetaDBs[prov], err = metadb.Open(ctx, cfg.MetaPath(prov), prov, kinds); err != nil {
			// A damaged catalog must not keep arrgo from starting: it is moved aside and an
			// empty one takes its place, restored from its backup by Start.
			moved, merr := moveAsideBroken(cfg.MetaPath(prov))
			if merr != nil {
				a.Close()
				return nil, fmt.Errorf("catalog %s: %w (and it could not be moved aside: %v)", prov, err, merr)
			}
			log.Error("catalog database damaged: moved aside", "provider", prov, "err", err, "moved_to", moved)
			if a.MetaDBs[prov], err = metadb.Open(ctx, cfg.MetaPath(prov), prov, kinds); err != nil {
				a.Close()
				return nil, err
			}
			if a.brokenCatalogs == nil {
				a.brokenCatalogs = map[string]string{}
			}
			a.brokenCatalogs[prov] = moved
		}
	}
	a.MetaTMDB = a.MetaDBs["tmdb"]
	mb, ol := musicbrainz.New(cfg.MusicBrainz.URL, a.Cache), openlibrary.New(cfg.OpenLibrary.URL, a.Cache)
	a.OpenLibrary = ol
	// Per kind, local packs first, then the live API; IMDb packs serve movies and series
	// when TMDB has no key and no packs.
	// Live providers (Settings → Metadata providers) come after, each only while it is connected.
	liveSearch, liveEnrich := a.liveProviders()
	a.Meta = &catalog.Chain{Providers: append([]core.MetadataProvider{a.MetaTMDB, a.TMDB, a.MetaDBs["imdb"],
		a.MetaDBs["musicbrainz"], mb, a.MetaDBs["openlibrary"], ol,
		catalog.Keyed{MetadataProvider: a.MetaDBs["libretro"], Key: "libretro"}}, liveSearch...), Enrichers: liveEnrich}
	a.Identify = &identify.Identifier{Index: a.Index, App: a.Repo, Details: a.Meta, Log: log, Guard: a.Load,
		RetryAfter: time.Duration(cfg.Index.Identify.RetryDays) * 24 * time.Hour,
		// The local catalogs, each asked on its own (no API calls)...
		Local: []core.MetadataProvider{a.MetaTMDB, a.MetaDBs["imdb"], a.MetaDBs["musicbrainz"], a.MetaDBs["openlibrary"],
			catalog.Keyed{MetadataProvider: a.MetaDBs["tvmaze"], Key: "tvmaze"},
			catalog.Keyed{MetadataProvider: a.MetaDBs["anilist"], Key: "anilist"},
			catalog.Keyed{MetadataProvider: a.MetaDBs["libretro"], Key: "libretro"}},
		// ...then the provider APIs for what they do not know, a few a minute.
		Live:          append([]core.MetadataProvider{a.TMDB, mb, ol}, liveSearch...),
		LivePerMinute: func() int { return cfg.Index.Identify.LivePerMinute },
		Language:      func() string { return a.Repo.Setting(context.Background(), web.SettingLanguage, "") }}
	// Folder and file names follow the pattern of each kind (Settings → Root folders).
	names := naming.Source(func(k core.MediaKind) string { return a.Repo.Setting(context.Background(), naming.SettingKey(k), "") })
	a.Kinds = media.Registry{core.KindMovie: movie.Handler{Naming: names}, core.KindTV: tv.Handler{Naming: names},
		core.KindMusic: music.Handler{Naming: names}, core.KindBook: book.Handler{Naming: names},
		core.KindGame: game.Handler{Naming: names, Verify: a.verifyGame}}

	key, err := pack.LoadOrCreateKey(filepath.Join(cfg.ConfigDir, "keys", "ed25519"))
	if err != nil {
		a.Close()
		return nil, fmt.Errorf("signing key: %w", err)
	}
	a.Packs = &indexpack.Service{App: a.Repo, Index: a.Index, Peers: a.Telegram, Key: key, Dir: filepath.Join(cfg.ConfigDir, "packs"),
		Fetch: a.Fetch, Log: log, Publisher: func() string {
			if n := a.Repo.Setting(context.Background(), "pack_publisher_name", ""); n != "" {
				return n
			}
			host, _ := os.Hostname()
			return "arrgo@" + host
		}}
	a.Feeds = &metanode.Subscriber{DBs: a.MetaDBs, App: a.Repo, Fetch: a.Fetch, Log: log,
		Feeds: func() []string { return strings.Fields(a.Repo.Setting(context.Background(), SettingMetaFeeds, "")) }}
	if cfg.Mode == "metanode" {
		for _, prov := range cfg.MetanodeProviders() {
			a.Nodes = append(a.Nodes, &metanode.Node{Source: a.metaSource(prov, ol), DB: a.MetaDBs[prov], Key: key,
				Publisher: a.Packs.Publisher, Dir: filepath.Join(cfg.ConfigDir, "packs", "outgoing", "meta", prov),
				FullEvery: time.Duration(cfg.Metanode.FullEveryDays) * 24 * time.Hour, Log: log})
		}
	}
	a.Batcher = &mediaserver.Batcher{Servers: a.Registry.MediaServers, Window: time.Duration(cfg.Engine.NotifyWindowSec) * time.Second, Log: log}
	a.Indexer = &indexer.Manager{Index: a.Index, App: a.Repo, Factories: a.Registry.SourceFactories(), Events: a.Events, Log: log,
		Workers: load.Workers(cfg.Limits.Workers), Guard: a.Load}
	a.Engine = &engine.Engine{App: a.Repo, Index: a.Index, Kinds: a.Kinds, Search: a.Indexer, Router: a.Registry.Router,
		Media: a.Batcher, Events: a.Events, Log: log, DataDir: cfg.DataDir, Meta: a.Meta,
		StalledAfter: time.Duration(cfg.Engine.StalledMin) * time.Minute, RemoveAfterSeeding: a.Registry.RemoveAfterSeeding}
	a.Engine.NameNew = a.nameNew
	a.Engine.WriteNFO = func() bool { return a.Repo.Setting(context.Background(), "write_nfo", "") == "true" }
	a.Engine.Language = func() string { return a.Repo.Setting(context.Background(), web.SettingLanguage, "") }
	a.Lists = &importlist.Runner{App: a.Repo, TMDB: a.TMDB, Meta: a.Meta, Add: a.Engine.Add, Fetch: a.Fetch, Log: log}
	a.Notify = &notify.Dispatcher{App: a.Repo, Log: log, ScriptDir: a.Registry.ScriptDir}
	a.Engine.Announce = a.Notify
	a.Engine.Unpack = &unpack.Xtractr{TmpDir: filepath.Join(cfg.DataDir, ".tmp", "unpack"),
		Limits: unpack.Limits{MaxTotalBytes: 500 << 30, MaxRatio: 100},
		Passwords: func() []string {
			return strings.Fields(a.Repo.Setting(context.Background(), SettingUnpackPasswords, ""))
		}}
	if pr := (&probe.Prober{}); pr.Available() {
		a.Engine.Probe = pr
	} else {
		log.Warn("ffprobe not found: real qualities will not be verified")
	}
	a.Scanner = &library.Scanner{App: a.Repo, Kinds: a.Kinds, Meta: a.Meta, Log: log, Guard: a.Load,
		MonitorNew: func() bool { return a.Repo.Setting(context.Background(), "scan.monitor_found", "") != "false" },
		Hold:       a.CatalogFirstIndexing,
		Changed: func(ctx context.Context, ids []int64) {
			a.Identify.WakeLibrary() // items found without provider ids
			for _, id := range ids {
				if err := a.Engine.EnsureJobs(ctx, id); err != nil {
					log.Debug("ensure jobs after scan", "entity_id", id, "err", err)
				}
			}
			// With the language forced for existing items, what scans find is renamed too.
			if _, force := a.libraryLanguage(ctx); force == views.ForceAll {
				go func() {
					if _, err := a.ApplyLanguage(context.WithoutCancel(ctx), ids); err != nil {
						log.Warn("library language", "err", err)
					}
				}()
			}
		}}
	if a.Engine.Probe != nil {
		a.Scanner.Probe = a.Engine.Probe
	}
	a.Indexer.OnNew = func(ctx context.Context, items []store.IndexedItem) {
		go a.Engine.RSSSync(context.WithoutCancel(ctx), items)
		a.Identify.Wake()
	}
	a.Identify.Identified = a.searchIdentified

	a.Health = &health.Checker{App: a.Repo, ConfigDir: cfg.ConfigDir, SolverURL: cfg.Solver.URL, FFprobe: a.Engine.Probe != nil,
		Clients:      func() []core.Downloader { return a.Registry.Router().Clients },
		MediaServers: a.Registry.MediaServers,
		MetadataOK:   a.MetadataFor,
		Sources: func() []health.SourceStatus {
			var out []health.SourceStatus
			for _, st := range a.Indexer.Statuses() {
				out = append(out, health.SourceStatus{Name: st.Name, Failures: st.Failures, LastError: st.LastError})
			}
			return out
		},
		Telegram: a.telegramHealth,
		Announce: a.Notify.Announce, Events: a.Events, Log: log}
	a.Web = web.New(web.Options{
		App: a.Repo, SecureCookie: cfg.SecureCookie, Version: version, Log: log, Events: a.Events,
		BaseURL: cfg.BaseURL, AllowedHosts: config.List(cfg.AllowedHosts), TrustedProxies: config.List(cfg.TrustedProxies),
		Limiter: web.NewLoginLimiter(cfg.Login.MaxAttempts, time.Duration(cfg.Login.WindowMin)*time.Minute),
		Backend: &web.Backend{Engine: a.Engine, Indexer: a.Indexer, Registry: a.Registry, Meta: a.Meta, Kinds: a.Kinds,
			Index: a.Index, MetadataFor: a.MetadataFor, TMDBKeySource: func() string { _, src := a.tmdbKey(); return src }, Catalogs: a, Backup: a.BackupNow, Scanner: a.Scanner, Load: a.Load,
			Health: a.Health, BackupDir: filepath.Join(cfg.ConfigDir, "backups"),
			Telegram: a.Telegram,
			Announce: func(ctx context.Context, e core.Event) { a.Notify.Announce(ctx, e) },
			Packs:    a.Packs, MetaPacks: a.metaPackInfo, SyncFeeds: func(ctx context.Context) (int, error) { return a.Feeds.Sync(ctx) },
			SyncLists:         func(ctx context.Context) (int, error) { return a.Lists.SyncAll(ctx, true) },
			ParseRulesChanged: a.parseRulesChanged,
			AfterSetup:        a.afterSetup,
			ApplyLanguage: func(ctx context.Context) {
				if _, err := a.ApplyLanguage(ctx, nil); err != nil {
					log.Warn("library language", "err", err)
				}
			},
			DebugOff:         a.ReindexLimitedCatalogs,
			RefreshCalendar:  a.RefreshCalendar,
			LocalTitle:       a.TMDB.LocalTitle,
			CalendarProgress: a.CalendarProgress},
	})
	if len(a.Nodes) > 0 {
		// Friends download the published metadata packs from here, without logging in.
		a.Web.E.GET("/packs/meta/*", echo.WrapHandler(http.StripPrefix("/packs/meta", metanode.Directory(a.Nodes))))
	}
	a.Web.OnComponentsChanged = func(table string) {
		if table == store.TableNotifiers {
			a.Notify.Invalidate()
		}
	}
	return a, nil
}

// searchIdentified searches the monitored library items that newly identified releases
// belong to: releases under a title the item is not known by are found this way.
func (a *App) searchIdentified(ctx context.Context, ids []store.Ident) {
	seen := map[int64]bool{}
	for _, id := range ids {
		pairs := map[string]string{}
		for p, v := range id.IDs {
			pairs[p] = v
		}
		if p, v, ok := strings.Cut(id.Key, ":"); ok {
			pairs[p] = v
		}
		for p, v := range pairs {
			e, err := a.Repo.EntityByProviderID(ctx, id.Kind, p, v)
			if err != nil || seen[e.ID] {
				continue
			}
			seen[e.ID] = true
			if !e.Monitored {
				continue
			}
			if err := a.Engine.SearchEntity(ctx, e.ID, false); err != nil {
				a.Log.Debug("search after identification", "entity_id", e.ID, "err", err)
			}
		}
	}
}

// Close closes the databases.
func (a *App) Close() {
	for _, db := range a.MetaDBs {
		if db != nil {
			db.Close()
		}
	}
	for _, db := range []*store.DB{a.CacheDB, a.IndexDB, a.AppDB} {
		if db != nil {
			db.Close()
		}
	}
}

// MetadataFor reports whether titles of kind can be looked up: for movies and series a TMDB
// key, a local catalog holding titles of the kind (IMDb, TMDB, TVmaze, AniList, also when
// filled from metadata packs) or a connected live provider that searches the kind; for the
// other kinds their keyless providers. It is cheap: the search asks it on every keystroke.
func (a *App) MetadataFor(k core.MediaKind) bool {
	if k != core.KindMovie && k != core.KindTV {
		return a.Meta.Available(k)
	}
	if a.TMDB.Configured() {
		return true
	}
	ctx := context.Background()
	for _, db := range a.MetaDBs {
		if db != nil && slices.Contains(db.Kinds(), k) && db.Has(ctx, k) {
			return true
		}
	}
	for _, d := range liveDefs {
		if d.search != nil && slices.Contains(d.Info.Kinds, k) && a.liveOn(d)() {
			return true
		}
	}
	return false
}

// metaPackInfo describes the metadata side for the packs page.
func (a *App) metaPackInfo(ctx context.Context) *views.MetaPackInfo {
	info := &views.MetaPackInfo{Mode: a.Cfg.Mode, Provider: strings.Join(a.Cfg.MetanodeProviders(), ", "), Feeds: a.Repo.Setting(ctx, SettingMetaFeeds, "")}
	for _, prov := range config.MetaProviders {
		for k, n := range a.MetaDBs[prov].Count(ctx) {
			info.Databases = append(info.Databases, fmt.Sprintf("meta-%s.db: %d %s", prov, n, k))
		}
	}
	if len(a.Nodes) > 0 {
		info.FeedURL = strings.TrimRight(a.Cfg.BaseURL, "/") + "/packs/meta/"
	}
	return info
}

// Start launches the background work without the HTTP server. In metanode mode only the
// provider sync, the backups and the sessions cleanup run.
//
// Periodic work is aligned to the wall clock (internal/kit/schedule): the sources, health
// checks, catalogs and import lists every two-hour cycle, the backlog every few cycles,
// maintenance and backups once a day, all at the same instants. In between, with nobody
// using the web and nothing downloading, arrgo does not touch the disks.
func (a *App) Start(ctx context.Context) {
	a.ctx = ctx
	sessions := &web.SQLiteStore{W: a.AppDB.W, R: a.AppDB.R}
	daily := func(ctx context.Context) {
		sessions.Cleanup(ctx)
		a.backupIfChanged(ctx)
	}
	if len(a.Nodes) > 0 {
		for _, n := range a.Nodes {
			schedule.Go(ctx, a.Log, "metanode", func(ctx context.Context) {
				n.Run(ctx, time.Duration(a.Cfg.Metanode.IntervalMin)*time.Minute)
			})
		}
		go schedule.Every(ctx, 24*time.Hour, daily)
		return
	}
	// Long-running loops restart after a panic (schedule.Go) instead of ending the process.
	schedule.Go(ctx, a.Log, "metadata feeds", func(ctx context.Context) {
		a.Feeds.Run(ctx, time.Duration(a.Cfg.Metadata.FeedSyncMin)*time.Minute)
	})
	schedule.Go(ctx, a.Log, "import lists", func(ctx context.Context) { a.Lists.Run(ctx, schedule.Cycle) })
	a.recoverBrokenCatalogs(ctx)
	a.resumeCatalogs(ctx)
	a.ReindexLimitedCatalogs(ctx)
	a.resumeUploads(ctx)
	go schedule.Every(ctx, schedule.Cycle, a.updateCatalogs)
	go schedule.Every(ctx, nightlyCheckEvery, a.nightlyGitHub)
	if err := a.Indexer.Start(ctx); err != nil {
		a.Log.Warn("some sources did not start", "err", err)
	}
	schedule.Go(ctx, a.Log, "engine", func(ctx context.Context) {
		a.Engine.Run(ctx, time.Duration(a.Cfg.Engine.TickSeconds)*time.Second, time.Duration(a.Cfg.Engine.BacklogIntervalMin)*time.Minute)
	})
	schedule.Go(ctx, a.Log, "library scanner", func(ctx context.Context) {
		a.Scanner.Run(ctx, time.Duration(a.Cfg.Scan.IntervalMin)*time.Minute, a.Cfg.Scan.Watch)
	})
	schedule.Go(ctx, a.Log, "identification", func(ctx context.Context) { a.Identify.Run(ctx, 24*time.Hour) })
	go schedule.Every(ctx, 24*time.Hour, func(ctx context.Context) {
		daily(ctx)
		a.maintenance(ctx)
	})
	schedule.Go(ctx, a.Log, "health checks", func(ctx context.Context) { a.Health.Loop(ctx, schedule.Cycle) })
	if a.Cfg.Telegram.LiveUpdates {
		schedule.Go(ctx, a.Log, "telegram updates", func(ctx context.Context) { telegram.RunUpdates(ctx, a.Telegram, a.wakeTelegramSource) })
	}
}

// Run starts the background loops and the HTTP server until ctx is cancelled.
func (a *App) Run(ctx context.Context) error {
	a.Start(ctx)
	// No WriteTimeout: /events streams for as long as a page is open.
	srv := &http.Server{Addr: a.Cfg.Listen, Handler: a.Web, ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout: 15 * time.Minute, IdleTimeout: 2 * time.Minute}
	errc := make(chan error, 1)
	go func() {
		a.Log.Info("arrgo started", "listen", a.Cfg.Listen, "mode", a.Cfg.Mode, "version", a.Version)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errc <- err
		}
	}()
	select {
	case <-ctx.Done():
	case err := <-errc:
		return fmt.Errorf("http server: %w", err)
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdown)
	a.Batcher.Flush(shutdown)
	a.Log.Info("arrgo stopped")
	return nil
}

// wakeTelegramSource polls the source of a channel that received a push update.
func (a *App) wakeTelegramSource(channelID int64) {
	ctx := context.Background()
	comps, err := a.Repo.Components(ctx, store.TableSources)
	if err != nil {
		return
	}
	for _, c := range comps {
		if c.Type != "telegram" || !c.Enabled {
			continue
		}
		if ch, err := a.Telegram.ForAccount(int64(c.Int("account", 0))).Resolve(ctx, c.Get("channel")); err == nil && ch.ID == channelID {
			a.Indexer.PollNow(c.ID)
		}
	}
}

// maintenance refreshes series and the release dates of recent movies, purges old index items and expired cache entries and empties
// the recycle bin. It runs once a day.
func (a *App) maintenance(ctx context.Context) {
	a.Engine.RefreshAll(ctx)
	a.refreshReleaseDates(ctx)
	a.dailyReleases(ctx)
	if n, err := a.Indexer.Purge(ctx, time.Duration(a.Cfg.Index.RetentionDays)*24*time.Hour); err != nil {
		a.Log.Warn("index purge", "err", err)
	} else if n > 0 {
		a.Log.Info("index purged", "items", n)
	}
	_ = a.Cache.Purge(ctx)
	if n, err := a.Engine.CleanRecycle(a.Cfg.Recycle.Days); err != nil {
		a.Log.Warn("recycle bin cleanup", "err", err)
	} else if n > 0 {
		a.Log.Info("recycle bin cleaned", "days", n)
	}
}

// BackupNow writes a hot copy of app.db into /config/backups and prunes old ones.
func (a *App) BackupNow(ctx context.Context) (string, error) {
	dir := filepath.Join(a.Cfg.ConfigDir, "backups")
	dst := filepath.Join(dir, "app-"+time.Now().Format("20060102-150405")+".db")
	if err := store.Backup(ctx, a.AppDB.W, dst); err != nil {
		return "", err
	}
	if err := pruneBackups(dir, a.Cfg.Backup.Keep); err != nil {
		a.Log.Warn("prune backups", "err", err)
	}
	return dst, nil
}

// backupIfChanged writes the daily backup, unless app.db has not changed since the newest one
// (a full copy of an unchanged database would only wake the disk).
func (a *App) backupIfChanged(ctx context.Context) {
	dir := filepath.Join(a.Cfg.ConfigDir, "backups")
	if newest := newestBackup(dir); !newest.IsZero() {
		changed := false
		for _, suffix := range []string{"", "-wal"} {
			if fi, err := os.Stat(a.Cfg.DBPath("app") + suffix); err == nil && fi.ModTime().After(newest) {
				changed = true
			}
		}
		if !changed {
			return
		}
	}
	if dst, err := a.BackupNow(ctx); err != nil {
		a.Log.Error("backup failed", "err", err)
	} else {
		a.Log.Debug("backup written", "path", dst)
	}
}

// newestBackup returns the modification time of the newest app-*.db in dir (zero if none).
func newestBackup(dir string) time.Time {
	var newest time.Time
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if !strings.HasPrefix(e.Name(), "app-") || !strings.HasSuffix(e.Name(), ".db") {
			continue
		}
		if fi, err := e.Info(); err == nil && fi.ModTime().After(newest) {
			newest = fi.ModTime()
		}
	}
	return newest
}

// pruneBackups keeps the newest `keep` app-*.db files.
func pruneBackups(dir string, keep int) error {
	if keep <= 0 {
		return nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	var names []string
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "app-") && strings.HasSuffix(e.Name(), ".db") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	for len(names) > keep {
		if err := os.Remove(filepath.Join(dir, names[0])); err != nil {
			return err
		}
		names = names[1:]
	}
	return nil
}
