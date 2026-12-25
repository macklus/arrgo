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
	"strings"
	"time"

	"github.com/macklus/arrgo/internal/catalog/metadb"
	"github.com/macklus/arrgo/internal/catalog/metanode"
	"github.com/macklus/arrgo/internal/catalog/prebuilt"
	"github.com/macklus/arrgo/internal/kit/config"
	"github.com/macklus/arrgo/internal/store"
	"github.com/macklus/arrgo/internal/web/views"
)

// Prebuilt catalogs: the catalogs whose data may be redistributed (MusicBrainz and Open
// Library) are built once by a scheduled workflow (`arrgo catalog build`) and published as
// release assets; instances download and install them instead of indexing the dumps.

// prebuiltBase is where the prebuilt catalog of a provider is published.
func (a *App) prebuiltBase(prov string) string {
	return strings.TrimRight(a.Cfg.Catalog.PrebuiltURL, "/") + "/catalog-" + prov
}

// prebuiltClient downloads the prebuilt catalogs (GBs: no overall timeout).
var prebuiltClient = &http.Client{}

// installPrebuilt downloads the provider's prebuilt catalog, checks it and replaces the
// content of its meta database with it.
func (a *App) installPrebuilt(ctx context.Context, def catalogDef) error {
	prov := def.Provider
	a.setCatalogPhase(prov, "Checking the prebuilt catalog…")
	base := a.prebuiltBase(prov)
	m, err := prebuilt.FetchManifest(ctx, prebuiltClient, base)
	if err != nil {
		return err
	}
	if m.Provider != prov {
		return fmt.Errorf("the prebuilt catalog is for %q", m.Provider)
	}
	migrations, err := store.MigrationFiles("meta")
	if err != nil {
		return err
	}
	if !slices.Contains(migrations, m.Schema) {
		return fmt.Errorf("the prebuilt catalog was built by a newer arrgo (schema %s): update arrgo", m.Schema)
	}
	// The download, then the restore's write-ahead log, each take about the database's size.
	if free := freeBytes(a.Cfg.MetaDir()); free > 0 && free < 2*m.Size+(256<<20) {
		return fmt.Errorf("not enough free space: the prebuilt catalog needs about %s free (%s now)",
			views.HumanSize(2*m.Size), views.HumanSize(free))
	}
	a.Log.Info("prebuilt catalog download started", "provider", prov, "built", m.BuiltAt, "size", m.Size)
	tmp := a.Cfg.MetaPath(prov) + ".download"
	defer func() {
		for _, f := range []string{tmp, tmp + "-wal", tmp + "-shm"} { // SQLite opens the file to restore it
			_ = os.Remove(f)
		}
	}()
	err = prebuilt.Download(ctx, prebuiltClient, base, m, tmp, func(done, total int64) {
		a.setCatalogPhase(prov, "Downloading the prebuilt catalog: "+views.HumanSize(done)+" of "+views.HumanSize(total))
		a.setCatalogProgress(prov, metanode.Progress{Stage: 1, Stages: 1, Label: "prebuilt catalog", Done: done, Total: total})
	})
	if err != nil {
		return err
	}
	a.setCatalogPhase(prov, "Installing the prebuilt catalog…")
	db := a.MetaDBs[prov]
	if err := prebuilt.Restore(ctx, db.W, tmp); err != nil {
		return fmt.Errorf("install: %w", err)
	}
	if err := store.Migrate(ctx, db.W, "meta"); err != nil {
		return err
	}
	_, _ = db.W.ExecContext(ctx, `PRAGMA wal_checkpoint(TRUNCATE)`)
	for k, v := range m.Filters {
		if err := a.Repo.SetSetting(ctx, catalogKey(prov, k), v); err != nil {
			return err
		}
	}
	if err := a.Repo.SetSetting(ctx, catalogKey(prov, "prebuilt"), m.BuiltAt.UTC().Format(time.RFC3339)); err != nil {
		return err
	}
	a.Log.Info("prebuilt catalog installed", "provider", prov, "built", m.BuiltAt, "items", m.Items)
	return nil
}

// BuildPrebuilt indexes a provider's catalog from its dumps into out/meta-<provider>.db with
// the options of its prebuilt catalog, and packs it into out (parts and manifest.json) for
// publishing. The database itself is removed afterwards.
func BuildPrebuilt(ctx context.Context, cfg config.Config, log *slog.Logger, prov, out string, partSize int64) (prebuilt.Manifest, error) {
	def, ok := catalogDefOf(prov)
	if !ok || def.Prebuilt == nil {
		return prebuilt.Manifest{}, fmt.Errorf("no prebuilt catalog for %q (only MusicBrainz and Open Library may be redistributed)", prov)
	}
	var src metanode.Source
	switch prov {
	case "musicbrainz":
		var types []string // the prebuilt catalog keeps every type
		if def.Prebuilt["albums_only"] == "true" {
			types = []string{"Album", "EP"}
		}
		src = &metanode.MusicBrainzSource{DumpURL: cfg.Metanode.MusicBrainz.DumpURL, Types: types, Log: log}
	case "openlibrary":
		src = &metanode.OpenLibrarySource{DumpURL: cfg.Metanode.OpenLibrary.DumpURL, APIURL: cfg.OpenLibrary.URL,
			RequireCover: def.Prebuilt["require_cover"] == "true", Log: log}
	default:
		return prebuilt.Manifest{}, fmt.Errorf("no prebuilt source for %q", prov)
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		return prebuilt.Manifest{}, err
	}
	dbPath := filepath.Join(out, "meta-"+prov+".db")
	for _, f := range []string{dbPath, dbPath + "-wal", dbPath + "-shm", dbPath + ".scratch"} {
		if err := os.Remove(f); err != nil && !errors.Is(err, os.ErrNotExist) {
			return prebuilt.Manifest{}, err
		}
	}
	db, err := metadb.Open(ctx, dbPath, prov, def.Kinds)
	if err != nil {
		return prebuilt.Manifest{}, err
	}
	closed := false
	defer func() {
		if !closed {
			db.Close()
		}
	}()
	if err := (&metanode.Node{Source: src, DB: db, Log: log}).Sync(ctx); err != nil {
		return prebuilt.Manifest{}, err
	}
	items := map[string]int{}
	for k, n := range db.Count(ctx) {
		items[string(k)] = n
	}
	log.Info("catalog indexed, compacting", "provider", prov, "items", items)
	if _, err := db.W.ExecContext(ctx, `VACUUM`); err != nil {
		return prebuilt.Manifest{}, err
	}
	if _, err := db.W.ExecContext(ctx, `PRAGMA wal_checkpoint(TRUNCATE)`); err != nil {
		return prebuilt.Manifest{}, err
	}
	db.Close()
	closed = true
	migrations, err := store.MigrationFiles("meta")
	if err != nil || len(migrations) == 0 {
		return prebuilt.Manifest{}, fmt.Errorf("meta migrations: %v", err)
	}
	built := time.Now().UTC()
	m, err := prebuilt.Pack(dbPath, out, "meta-"+prov+"-"+built.Format("20060102T1504")+".db.zst.", prebuilt.Manifest{Provider: prov,
		Schema: migrations[len(migrations)-1], BuiltAt: built, Items: items, Filters: def.Prebuilt}, partSize)
	if err != nil {
		return m, err
	}
	for _, f := range []string{dbPath, dbPath + "-wal", dbPath + "-shm"} {
		os.Remove(f)
	}
	return m, nil
}
