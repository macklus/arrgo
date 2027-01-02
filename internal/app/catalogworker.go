package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/klauspost/compress/zstd"

	"github.com/macklus/arrgo/internal/catalog/metadb"
	"github.com/macklus/arrgo/internal/catalog/metanode"
	"github.com/macklus/arrgo/internal/catalog/prebuilt"
	"github.com/macklus/arrgo/internal/catalog/providers/anilist"
	"github.com/macklus/arrgo/internal/catalog/providers/libretro"
	"github.com/macklus/arrgo/internal/catalog/providers/openlibrary"
	"github.com/macklus/arrgo/internal/catalog/providers/tmdb"
	"github.com/macklus/arrgo/internal/catalog/providers/tvmaze"
	"github.com/macklus/arrgo/internal/kit/config"
	"github.com/macklus/arrgo/internal/kit/ghrelease"
	"github.com/macklus/arrgo/internal/store"
	"github.com/macklus/arrgo/internal/web"
)

// ErrNoFullBackup: the repository has no full backup of TMDB, the one catalog the worker
// cannot build from scratch (about 10 hours of API calls, longer than a runner lasts); the
// command reports it as a warning, not a failure.
var ErrNoFullBackup = errors.New("no full backup")

// WorkerProviders are the catalogs the worker keeps in the repository: IMDb and TMDB with
// daily changes (workerProviders), the others with a new full backup once the current one is
// FullEvery old.
func WorkerProviders() []string {
	out := make([]string, 0, len(catalogDefs))
	for _, d := range catalogDefs {
		out = append(out, d.Provider)
	}
	return out
}

// WorkerOptions are the inputs of `arrgo catalog worker`.
type WorkerOptions struct {
	Provider string // any catalog (see WorkerProviders)
	Work     string // scratch folder (tens of GB free)
	Repo     string // owner/name of the private catalogs repository
	Token    string // with Contents: read and write on it
	API      string // GitHub API base ("" = api.github.com)
	TMDBKey  string // the owner's TMDB key (tmdb only)
	// Catalog options; unset (Language nil, numbers < 0) = those the full backup was made
	// with, else the defaults.
	Language      *string
	MinVotes      int
	MinPopularity float64
	// FullEvery is how old the full backup may get before the worker publishes a new one
	// (0 = a week): the delta then starts again from it, so it stays small. Catalogs without
	// daily changes are only refreshed then.
	FullEvery time.Duration
	Now       func() time.Time
}

// RunCatalogWorker brings one catalog of the private repository up to date. IMDb and TMDB:
// it installs the newest full backup and the published changes, syncs the provider,
// publishes a new full backup when the current one is older than FullEvery, and publishes the
// changes since the full backup as arrgo-delta-<provider>. The others: once their full
// backup is FullEvery old it syncs it and publishes a new one. A catalog missing from the
// repository is built from scratch and published (all but TMDB: ErrNoFullBackup).
func RunCatalogWorker(ctx context.Context, cfg config.Config, log *slog.Logger, o WorkerOptions) error {
	prov := o.Provider
	def, ok := catalogDefOf(prov)
	if !ok {
		return fmt.Errorf("the worker keeps %s, not %q", strings.Join(WorkerProviders(), ", "), prov)
	}
	deltas := slices.Contains(workerProviders, prov)
	if o.Repo == "" || o.Token == "" {
		return errors.New("the repository and its token are needed (GITHUB_REPOSITORY, GITHUB_TOKEN)")
	}
	if prov == "tmdb" && o.TMDBKey == "" {
		return errors.New("the TMDB catalog needs your TMDB key (ARRGO_TMDB_API_KEY)")
	}
	now := time.Now
	if o.Now != nil {
		now = o.Now
	}
	fullEvery := o.FullEvery
	if fullEvery <= 0 {
		fullEvery = 7 * 24 * time.Hour
	}
	c := &ghrelease.Client{API: o.API, Repo: o.Repo, Token: o.Token}
	if err := os.MkdirAll(o.Work, 0o755); err != nil {
		return err
	}
	rels, err := c.Releases(ctx)
	if err != nil {
		return err
	}
	dbPath := filepath.Join(o.Work, "meta-"+prov+".db")
	for _, f := range []string{dbPath, dbPath + "-wal", dbPath + "-shm", dbPath + ".scratch"} {
		if err := os.Remove(f); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	full, ok := newestCatalogRelease(rels, prov)
	if !ok {
		if prov == "tmdb" {
			return fmt.Errorf("%w of %s in %s: its first indexing takes about 10 hours, longer than a runner lasts; upload it once from arrgo (Settings → Backups → Upload now)", ErrNoFullBackup, prov, o.Repo)
		}
		return buildWorkerCatalog(ctx, cfg, log, o, c, def, dbPath, deltas, now)
	}

	// 1. The full backup.
	client, base := c.FileClient(full)
	m, err := prebuilt.FetchManifest(ctx, client, base)
	if err != nil {
		return fmt.Errorf("%s: %w", full.Tag, err)
	}
	if !deltas && now().Sub(m.BuiltAt) < fullEvery {
		log.Info("full backup recent enough: nothing to do", "provider", prov, "release", full.Tag,
			"built", m.BuiltAt.UTC(), "next", m.BuiltAt.Add(fullEvery).UTC())
		return nil
	}
	log.Info("downloading the full backup", "release", full.Tag, "size", m.Size)
	if err := prebuilt.Download(ctx, client, base, m, dbPath, nil); err != nil {
		return fmt.Errorf("%s: %w", full.Tag, err)
	}
	db, err := metadb.Open(ctx, dbPath, prov, def.Kinds)
	if err != nil {
		return err
	}
	closed := false
	defer func() {
		if !closed {
			db.Close()
		}
	}()
	fullLast, _ := strconv.ParseInt(db.State(ctx, "last_sync"), 10, 64)
	if fullLast == 0 {
		return fmt.Errorf("%s has no last update time: upload a newer backup from arrgo", full.Tag)
	}

	// 2. The changes published since (yesterday's run).
	if !deltas {
		// No daily changes: synced and published again as a new full backup.
		filters := workerFilters(cfg, o, m, db, prov)
		if err := syncWorkerCatalog(ctx, cfg, log, o, db, prov, filters, now); err != nil {
			return err
		}
		lastSync, _ := strconv.ParseInt(db.State(ctx, "last_sync"), 10, 64)
		schema, err := lastMetaSchema()
		if err != nil {
			return err
		}
		tag, err := publishWorkerFull(ctx, c, log, db, def, o.Work, schema, lastSync, filters, now().UTC())
		if err != nil {
			return fmt.Errorf("new full backup: %w", err)
		}
		log.Info("catalog worker done", "provider", prov, "release", tag)
		return nil
	}
	if d, drel, ok, err := fetchDelta(ctx, c, rels, prov); err != nil {
		log.Warn("published changes not read: syncing from the full backup", "err", err)
	} else if ok && d.From <= fullLast && d.To > fullLast {
		dc, dbase := c.FileClient(drel)
		tmp := filepath.Join(o.Work, d.File)
		if err := downloadDelta(ctx, dc, dbase, d, tmp, nil); err != nil {
			return fmt.Errorf("published changes: %w", err)
		}
		n, err := applyDeltaFile(ctx, db, tmp, fullLast, nil)
		os.Remove(tmp)
		if err != nil {
			return fmt.Errorf("published changes: %w", err)
		}
		state := map[string]string{}
		for k, v := range d.State {
			if k != metadb.StateProvider && k != metanode.StateLimited {
				state[k] = v
			}
		}
		state["last_sync"] = strconv.FormatInt(d.To, 10)
		if err := db.SetStates(ctx, state); err != nil {
			return err
		}
		log.Info("published changes applied", "changes", n, "to", time.Unix(d.To, 0).UTC())
	}

	// 3. The sync.
	filters := workerFilters(cfg, o, m, db, prov)
	if err := syncWorkerCatalog(ctx, cfg, log, o, db, prov, filters, now); err != nil {
		return err
	}
	lastSync, _ := strconv.ParseInt(db.State(ctx, "last_sync"), 10, 64)
	schema, err := lastMetaSchema()
	if err != nil {
		return err
	}

	// 4. A new full backup once the current one is old. Today's changes still start from the
	// previous one, so an instance updated yesterday follows them without downloading the new
	// backup; tomorrow's start from the new one.
	baseTag, from := full.Tag, fullLast
	if now().Sub(m.BuiltAt) >= fullEvery {
		tag, err := publishWorkerFull(ctx, c, log, db, def, o.Work, schema, lastSync, filters, now().UTC())
		if err != nil {
			return fmt.Errorf("new full backup: %w", err)
		}
		baseTag = tag
	}

	// 5. The changes since the full backup.
	d, path, err := writeWorkerDelta(ctx, db, o.Work, prov, schema, baseTag, from, lastSync, now().UTC())
	if err != nil {
		return err
	}
	db.Close()
	closed = true
	if err := publishWorkerDelta(ctx, c, log, d, path); err != nil {
		return fmt.Errorf("publishing the changes: %w", err)
	}
	log.Info("catalog worker done", "provider", prov, "base", baseTag, "changes", d.Count, "size", d.Size,
		"to", time.Unix(lastSync, 0).UTC())
	return nil
}

// buildWorkerCatalog indexes a catalog the repository lacks from scratch and publishes it as
// its first full backup (and, for IMDb, an empty set of changes that starts from it).
func buildWorkerCatalog(ctx context.Context, cfg config.Config, log *slog.Logger, o WorkerOptions, c *ghrelease.Client,
	def catalogDef, dbPath string, deltas bool, now func() time.Time) error {
	prov := def.Provider
	log.Info("not in the repository yet: indexing it from scratch", "provider", prov)
	db, err := metadb.Open(ctx, dbPath, prov, def.Kinds)
	if err != nil {
		return err
	}
	defer db.Close()
	filters := workerFilters(cfg, o, prebuilt.Manifest{}, db, prov)
	if err := syncWorkerCatalog(ctx, cfg, log, o, db, prov, filters, now); err != nil {
		return err
	}
	lastSync, _ := strconv.ParseInt(db.State(ctx, "last_sync"), 10, 64)
	if lastSync == 0 {
		return errors.New("the first indexing ended without an update time")
	}
	schema, err := lastMetaSchema()
	if err != nil {
		return err
	}
	tag, err := publishWorkerFull(ctx, c, log, db, def, o.Work, schema, lastSync, filters, now().UTC())
	if err != nil {
		return fmt.Errorf("first full backup: %w", err)
	}
	if deltas {
		d, path, err := writeWorkerDelta(ctx, db, o.Work, prov, schema, tag, lastSync, lastSync, now().UTC())
		if err != nil {
			return err
		}
		if err := publishWorkerDelta(ctx, c, log, d, path); err != nil {
			return fmt.Errorf("publishing the changes: %w", err)
		}
	}
	log.Info("catalog worker done: first full backup published", "provider", prov, "release", tag)
	return nil
}

// syncWorkerCatalog syncs db from the provider with the given options.
func syncWorkerCatalog(ctx context.Context, cfg config.Config, log *slog.Logger, o WorkerOptions, db *metadb.DB,
	prov string, filters map[string]string, now func() time.Time) error {
	src, err := workerSource(cfg, log, o, prov, filters)
	if err != nil {
		return err
	}
	log.Info("syncing", "provider", prov, "options", filters)
	sctx := metanode.WithProgress(ctx, progressLogger(log))
	return (&metanode.Node{Source: src, DB: db, Log: log, Now: now}).Sync(sctx)
}

// lastMetaSchema is the last migration of the catalogs' databases.
func lastMetaSchema() (string, error) {
	migrations, err := store.MigrationFiles("meta")
	if err != nil || len(migrations) == 0 {
		return "", fmt.Errorf("meta migrations: %v", err)
	}
	return migrations[len(migrations)-1], nil
}

// workerFilters are the catalog options of the sync: those given, else the ones the full
// backup was made with, else the defaults (for a catalog with a prebuilt catalog, its
// options).
func workerFilters(cfg config.Config, o WorkerOptions, m prebuilt.Manifest, db *metadb.DB, prov string) map[string]string {
	f := map[string]string{}
	switch {
	case o.Language != nil:
		f["language"] = *o.Language
	case m.Filters["language"] != "":
		f["language"] = m.Filters["language"]
	case prov == "imdb":
		// Older backups carry no options: the titles' language is in the dataset mark.
		if _, lang, ok := strings.Cut(db.State(context.Background(), "dataset"), "|akas:"); ok {
			f["language"] = lang
		}
	}
	switch prov {
	case "imdb":
		n := cfg.Catalog.IMDbMinVotes
		if v, err := strconv.Atoi(m.Filters["min_votes"]); err == nil && v >= 0 {
			n = v
		}
		if o.MinVotes >= 0 {
			n = o.MinVotes
		}
		f["min_votes"] = strconv.Itoa(n)
	case "tmdb":
		p := cfg.Catalog.TMDBMinPopularity
		if v, err := strconv.ParseFloat(m.Filters["min_popularity"], 64); err == nil && v >= 0 {
			p = v
		}
		if o.MinPopularity >= 0 {
			p = o.MinPopularity
		}
		f["min_popularity"] = strconv.FormatFloat(p, 'f', -1, 64)
	case "musicbrainz", "openlibrary":
		name := map[string]string{"musicbrainz": "albums_only", "openlibrary": "require_cover"}[prov]
		v := m.Filters[name]
		if v != "true" && v != "false" {
			d, _ := catalogDefOf(prov)
			v = d.Prebuilt[name]
		}
		f[name] = v
	default:
		delete(f, "language") // the other sources have no language option
	}
	return f
}

func workerSource(cfg config.Config, log *slog.Logger, o WorkerOptions, prov string, f map[string]string) (metanode.Source, error) {
	lang := f["language"]
	switch prov {
	case "imdb":
		n, _ := strconv.Atoi(f["min_votes"])
		return &metanode.IMDbSource{DatasetURL: cfg.Metanode.IMDb.DatasetURL, WikidataURL: cfg.Metanode.IMDb.WikidataURL,
			MinVotes: n, Language: lang, Log: log}, nil
	case "tmdb":
		p, _ := strconv.ParseFloat(f["min_popularity"], 64)
		key := o.TMDBKey
		client := &tmdb.Client{BaseURL: cfg.TMDB.URL, Key: func() string { return key }, Language: func() string { return lang }}
		return &metanode.TMDBSource{TMDB: client, ExportURL: cfg.Metanode.TMDB.ExportURL, MinPopularity: p, Log: log}, nil
	case "musicbrainz":
		s := &metanode.MusicBrainzSource{DumpURL: cfg.Metanode.MusicBrainz.DumpURL, Log: log}
		if f["albums_only"] == "true" {
			s.Types = []string{"Album", "EP"}
		}
		return s, nil
	case "openlibrary":
		return &metanode.OpenLibrarySource{DumpURL: cfg.Metanode.OpenLibrary.DumpURL, APIURL: cfg.OpenLibrary.URL,
			RequireCover: f["require_cover"] == "true", MaxChanges: cfg.Metanode.OpenLibrary.MaxChanges,
			API: openlibrary.New(cfg.OpenLibrary.URL, nil), Log: log}, nil
	case "tvmaze":
		return &metanode.TVmazeSource{API: tvmaze.New(liveURL("tvmaze"), nil, nil)}, nil
	case "anilist":
		return &metanode.AniListSource{API: anilist.New(liveURL("anilist"), nil, nil)}, nil
	case "libretro":
		return &metanode.LibretroSource{API: libretro.New(liveURL("libretro")), Log: log}, nil
	}
	return nil, fmt.Errorf("no worker source for %q", prov)
}

// progressLogger logs each stage of the sync and every tenth of it.
func progressLogger(log *slog.Logger) func(metanode.Progress) {
	var last metanode.Progress
	lastTenth := -1
	return func(p metanode.Progress) {
		tenth := -1
		if f := p.Fraction(); f >= 0 {
			tenth = int(f * 10)
		}
		if p.Stage == last.Stage && p.Label == last.Label && p.Step == last.Step && tenth == lastTenth {
			return
		}
		last, lastTenth = p, tenth
		log.Info("sync progress", "stage", fmt.Sprintf("%d/%d", p.Stage, p.Stages), "reading", p.Label,
			"step", p.Step, "done", fmt.Sprintf("%d%%", max(tenth, 0)*10))
	}
}

// publishWorkerFull packs the database as a backup and publishes it as a new
// arrgo-catalog-<provider>-<backup> release (draft until complete), then deletes the older ones.
func publishWorkerFull(ctx context.Context, c *ghrelease.Client, log *slog.Logger, db *metadb.DB, def catalogDef,
	work, schema string, lastSync int64, filters map[string]string, now time.Time) (string, error) {
	prov := def.Provider
	dir := filepath.Join(work, "full")
	if err := os.RemoveAll(dir); err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	copyPath := filepath.Join(dir, "copy.db")
	if err := store.Backup(ctx, db.R, copyPath); err != nil {
		return "", err
	}
	items := map[string]int{}
	for k, n := range db.Count(ctx) {
		items[string(k)] = n
	}
	m, err := prebuilt.PackWith(copyPath, dir, "meta-"+prov+".db.zst.", prebuilt.Manifest{Provider: prov, Schema: schema,
		BuiltAt: now, LastSync: lastSync, Items: items, Filters: filters}, prebuilt.PackOptions{PartSize: catalogBackupPartSize})
	if err != nil {
		return "", err
	}
	if err := os.Remove(copyPath); err != nil {
		return "", err
	}
	tag := githubTag(prov, now.Format(backupStamp))
	body := fmt.Sprintf("Backup of the %s catalog of arrgo, made by the catalogs worker, updated to %s: %d titles.",
		def.Label, time.Unix(lastSync, 0).UTC().Format("2006-01-02 15:04 UTC"), itemsOf(m))
	rel, err := c.CreateRelease(ctx, tag, def.Label+" catalog, "+now.Format("2006-01-02"), body, true)
	if err != nil {
		return "", err
	}
	files := append([]string{}, partNames(m)...)
	files = append(files, "manifest.json") // last: a release without it is not complete
	for _, name := range files {
		log.Info("uploading", "release", tag, "file", name)
		if _, err := uploadWorkerFile(ctx, c, rel, filepath.Join(dir, name), name); err != nil {
			return "", err
		}
	}
	if _, err := c.Publish(ctx, rel); err != nil {
		return "", err
	}
	rels, err := c.Releases(ctx)
	if err != nil {
		return "", err
	}
	for _, r := range rels {
		if r.Tag != tag && strings.HasPrefix(r.Tag, githubTagPrefix+prov+"-") {
			if err := c.DeleteRelease(ctx, r); err != nil {
				log.Warn("older full backup not deleted", "release", r.Tag, "err", err)
			}
		}
	}
	log.Info("new full backup published", "release", tag, "titles", itemsOf(m))
	return tag, nil
}

func partNames(m prebuilt.Manifest) []string {
	out := make([]string, 0, len(m.Parts))
	for _, p := range m.Parts {
		out = append(out, p.Name)
	}
	return out
}

// writeWorkerDelta writes the changes after from into work as zstd ndjson.
func writeWorkerDelta(ctx context.Context, db *metadb.DB, work, prov, schema, baseTag string, from, to int64, now time.Time) (catalogDelta, string, error) {
	d := catalogDelta{Format: DeltaFormat, Provider: prov, Schema: schema, Base: baseTag, From: from, To: to,
		File: fmt.Sprintf("delta-%s-%d.ndjson.zst", prov, to), BuiltAt: now}
	path := filepath.Join(work, d.File)
	out, err := os.Create(path)
	if err != nil {
		return d, "", err
	}
	defer out.Close()
	h := sha256.New()
	var size int64
	w := io.MultiWriter(out, h, countFunc(func(n int64) { size += n }))
	enc, err := zstd.NewWriter(w, zstd.WithEncoderLevel(zstd.SpeedBetterCompression))
	if err != nil {
		return d, "", err
	}
	if d.Count, err = db.WriteDelta(ctx, enc, from); err != nil {
		enc.Close()
		return d, "", err
	}
	if err := enc.Close(); err != nil {
		return d, "", err
	}
	if err := out.Sync(); err != nil {
		return d, "", err
	}
	d.Size, d.SHA256 = size, hex.EncodeToString(h.Sum(nil))
	if d.State, err = db.States(ctx); err != nil {
		return d, "", err
	}
	delete(d.State, metadb.StateProvider)
	delete(d.State, metanode.StateLimited)
	return d, path, nil
}

// publishWorkerDelta replaces the files of the arrgo-delta-<provider> release: the new
// changes first, then delta.json that names them, then the older files.
func publishWorkerDelta(ctx context.Context, c *ghrelease.Client, log *slog.Logger, d catalogDelta, path string) error {
	tag := githubDeltaTag(d.Provider)
	rels, err := c.Releases(ctx)
	if err != nil {
		return err
	}
	var rel ghrelease.Release
	if i := slices.IndexFunc(rels, func(r ghrelease.Release) bool { return r.Tag == tag }); i >= 0 {
		rel = rels[i]
		if rel.Draft {
			if rel, err = c.Publish(ctx, rel); err != nil {
				return err
			}
		}
	} else {
		body := "Changes of the " + d.Provider + " catalog since its full backup, published every day by the catalogs worker. arrgo applies them every night (Settings → Backups)."
		if rel, err = c.CreateRelease(ctx, tag, d.Provider+" catalog changes", body, false); err != nil {
			return err
		}
	}
	log.Info("uploading", "release", tag, "file", d.File, "changes", d.Count, "size", d.Size)
	if rel, err = uploadWorkerFile(ctx, c, rel, path, d.File); err != nil {
		return err
	}
	b, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return err
	}
	manifest := path + ".json"
	if err := os.WriteFile(manifest, b, 0o644); err != nil {
		return err
	}
	defer os.Remove(manifest)
	if rel, err = uploadWorkerFile(ctx, c, rel, manifest, deltaManifestName); err != nil {
		return err
	}
	log.Info("changes published", "release", tag, "file", d.File)
	// The changes are published: an older file left behind is only clutter, removed next time.
	for _, a := range rel.Assets {
		if a.Name != d.File && a.Name != deltaManifestName {
			if err := c.DeleteAsset(ctx, a); err != nil {
				log.Warn("older file not deleted: it is tried again next time", "release", tag, "file", a.Name, "err", err)
			}
		}
	}
	return nil
}

// uploadWorkerFile uploads path as the asset name of rel, replacing one with that name, and
// returns the release with its assets as they are now. It tries three times.
func uploadWorkerFile(ctx context.Context, c *ghrelease.Client, rel ghrelease.Release, path, name string) (ghrelease.Release, error) {
	st, err := os.Stat(path)
	if err != nil {
		return rel, err
	}
	for try := 1; ; try++ {
		for _, a := range rel.Assets {
			if a.Name == name {
				if err := c.DeleteAsset(ctx, a); err != nil {
					return rel, err
				}
			}
		}
		in, err := os.Open(path)
		if err != nil {
			return rel, err
		}
		_, err = c.Upload(ctx, rel, name, in, st.Size())
		in.Close()
		if rels, lerr := c.Releases(ctx); lerr == nil {
			if i := slices.IndexFunc(rels, func(r ghrelease.Release) bool { return r.ID == rel.ID }); i >= 0 {
				rel = rels[i]
			}
		}
		if err == nil || try == 3 || ctx.Err() != nil {
			return rel, err
		}
		var ge *ghrelease.Error
		if errors.As(err, &ge) && (ge.Status == 401 || ge.Status == 403 || ge.Status == 404) {
			return rel, err
		}
		select {
		case <-ctx.Done():
			return rel, ctx.Err()
		case <-time.After(time.Duration(try) * catalogPushRetryWait):
		}
	}
}

// catalogFilters are the options a catalog is built with, written in its backups so the
// worker syncs it the same way.
func (a *App) catalogFilters(prov string) map[string]string {
	ctx := context.Background()
	switch s := a.catalogSource(prov).(type) {
	case *metanode.IMDbSource:
		return map[string]string{"language": s.Language, "min_votes": strconv.Itoa(s.MinVotes)}
	case *metanode.TMDBSource:
		return map[string]string{"language": a.Repo.Setting(ctx, web.SettingLanguage, ""),
			"min_popularity": strconv.FormatFloat(s.MinPopularity, 'f', -1, 64)}
	case *metanode.MusicBrainzSource:
		albums := len(s.Types) > 0 && !slices.Contains(s.Types, "Single")
		return map[string]string{"albums_only": strconv.FormatBool(albums)}
	case *metanode.OpenLibrarySource:
		return map[string]string{"require_cover": strconv.FormatBool(s.RequireCover)}
	}
	return nil
}
