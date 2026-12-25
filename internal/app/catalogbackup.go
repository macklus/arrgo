package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/macklus/arrgo/internal/catalog/metanode"
	"github.com/macklus/arrgo/internal/catalog/prebuilt"
	"github.com/macklus/arrgo/internal/store"
	"github.com/macklus/arrgo/internal/web/views"
)

// Local catalog backups: a catalog's meta DB copied while in use (VACUUM INTO), compressed
// with zstd into <catalog_dir>/<provider>/<time>/ with a manifest, in the prebuilt catalogs'
// format. The sync state (last_sync, the dump or dataset read, the changes day) lives inside
// the meta DB, so a restored catalog updates itself from the moment it was backed up instead
// of downloading everything again. The catalog options travel in the manifest.

// SettingCatalogBackupAuto turns on a backup of each catalog after its updates, at most weekly.
const SettingCatalogBackupAuto = "catalog.backup_auto"

// catalogAutoBackupEvery is the least time between two automatic backups of a catalog.
const catalogAutoBackupEvery = 7 * 24 * time.Hour

// catalogOptionNames are the catalog options kept in app.db that a backup carries.
var catalogOptionNames = []string{"min_votes", "min_popularity", "albums_only", "require_cover"}

// backupStamp names a backup folder; sorting the names sorts them by time.
const backupStamp = "20060102-150405.000"

// CatalogBackups lists the backups of every catalog (newest first) and whether automatic
// backups are on.
func (a *App) CatalogBackups(ctx context.Context) views.CatalogBackups {
	out := views.CatalogBackups{Dir: a.Cfg.CatalogBackupDir(), Auto: a.Repo.Setting(ctx, SettingCatalogBackupAuto, "") == "true",
		Keep: a.Cfg.Backup.CatalogKeep}
	info := a.CatalogInfo(ctx)
	all := append([]views.Catalog{}, info.Catalogs...)
	for _, l := range info.Live {
		if l.Catalog != nil {
			all = append(all, *l.Catalog)
		}
	}
	for _, c := range all {
		row := views.CatalogBackupRow{Catalog: c, Message: a.Repo.Setting(ctx, catalogKey(c.Provider, "backup_result"), "")}
		row.Backups = a.catalogBackups(c.Provider)
		if !c.Indexed() && len(row.Backups) == 0 {
			continue
		}
		out.Rows = append(out.Rows, row)
	}
	return out
}

// catalogBackups lists the complete backups of a catalog, newest first.
func (a *App) catalogBackups(prov string) []views.CatalogBackup {
	dir := filepath.Join(a.Cfg.CatalogBackupDir(), prov)
	entries, _ := os.ReadDir(dir)
	var out []views.CatalogBackup
	for _, e := range entries {
		if !e.IsDir() || strings.HasSuffix(e.Name(), ".partial") {
			continue
		}
		m, err := readManifest(filepath.Join(dir, e.Name()))
		if err != nil || m.Provider != prov {
			continue
		}
		b := views.CatalogBackup{Name: e.Name(), At: m.BuiltAt, Size: m.Size}
		for _, p := range m.Parts {
			b.Packed += p.Size
		}
		for _, n := range m.Items {
			b.Items += n
		}
		if m.LastSync > 0 {
			b.LastSync = time.Unix(m.LastSync, 0)
		}
		out = append(out, b)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name > out[j].Name })
	return out
}

func readManifest(dir string) (prebuilt.Manifest, error) {
	var m prebuilt.Manifest
	b, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		return m, err
	}
	if err := json.Unmarshal(b, &m); err != nil {
		return m, err
	}
	if m.Format != prebuilt.Format || len(m.Parts) == 0 {
		return m, errors.New("not a catalog backup")
	}
	return m, nil
}

// BackUpCatalog writes a backup of a catalog in the background (its turn among the catalogs).
func (a *App) BackUpCatalog(prov string) error {
	a.setCatalogBackupResult(prov, "")
	return a.startCatalog(prov, catalogRun{backup: true})
}

// RestoreCatalog replaces a catalog with one of its backups in the background, then updates it
// from the moment it was backed up.
func (a *App) RestoreCatalog(prov, name string) error {
	if !slices.ContainsFunc(a.catalogBackups(prov), func(b views.CatalogBackup) bool { return b.Name == name }) {
		return errors.New("no such backup")
	}
	a.setCatalogBackupResult(prov, "")
	return a.startCatalog(prov, catalogRun{restore: name})
}

// SetCatalogBackupAuto turns the automatic backups on or off.
func (a *App) SetCatalogBackupAuto(ctx context.Context, on bool) error {
	return a.Repo.SetSetting(ctx, SettingCatalogBackupAuto, strconv.FormatBool(on))
}

func (a *App) setCatalogBackupResult(prov, msg string) {
	_ = a.Repo.SetSetting(context.Background(), catalogKey(prov, "backup_result"), msg)
}

// backUpCatalog writes the backup; it runs in the catalog's turn, so no sync writes meanwhile.
func (a *App) backUpCatalog(ctx context.Context, def catalogDef) (string, error) {
	prov := def.Provider
	db := a.MetaDBs[prov]
	lastSync, _ := strconv.ParseInt(db.State(ctx, "last_sync"), 10, 64)
	if lastSync == 0 {
		return "", errors.New("the catalog has not finished its first indexing")
	}
	if db.State(ctx, metanode.StateLimited) == "true" {
		return "", errors.New("the catalog was cut by the debug mode: index it fully first")
	}
	root := filepath.Join(a.Cfg.CatalogBackupDir(), prov)
	if err := os.MkdirAll(root, 0o750); err != nil {
		return "", fmt.Errorf("backup folder: %w", err)
	}
	// The copy (at most the catalog's size) plus the compressed parts (about a third).
	if st, err := os.Stat(a.Cfg.MetaPath(prov)); err == nil {
		if free := freeBytes(root); free > 0 && free < st.Size()*3/2+(256<<20) {
			return "", fmt.Errorf("not enough free space in %s: the backup needs about %s free (%s now)",
				root, views.HumanSize(st.Size()*3/2), views.HumanSize(free))
		}
	}
	now := time.Now().UTC()
	final := filepath.Join(root, now.Format(backupStamp))
	work := final + ".partial"
	if err := os.MkdirAll(work, 0o750); err != nil {
		return "", err
	}
	ok := false
	defer func() {
		if !ok {
			_ = os.RemoveAll(work)
		}
	}()
	a.setCatalogPhase(prov, "Backing up: copying the catalog…")
	a.Log.Info("catalog backup started", "provider", prov, "to", final)
	copyPath := filepath.Join(work, "copy.db")
	if err := store.Backup(ctx, db.R, copyPath); err != nil {
		return "", err
	}
	items := map[string]int{}
	for k, n := range db.Count(ctx) {
		items[string(k)] = n
	}
	opts := map[string]string{}
	for _, name := range catalogOptionNames {
		if v := a.Repo.Setting(ctx, catalogKey(prov, name), ""); v != "" {
			opts[name] = v
		}
	}
	migrations, err := store.MigrationFiles("meta")
	if err != nil || len(migrations) == 0 {
		return "", fmt.Errorf("meta migrations: %v", err)
	}
	m, err := prebuilt.PackWith(copyPath, work, "meta-"+prov+".db.zst.", prebuilt.Manifest{Provider: prov,
		Schema: migrations[len(migrations)-1], BuiltAt: now, LastSync: lastSync, Items: items, Filters: opts},
		prebuilt.PackOptions{Progress: func(done, total int64) {
			a.setCatalogPhase(prov, "Backing up: compressing "+views.HumanSize(done)+" of "+views.HumanSize(total))
			a.setCatalogProgress(prov, metanode.Progress{Stage: 1, Stages: 1, Label: "backup", Done: done, Total: total})
		}})
	if err != nil {
		return "", err
	}
	if err := os.Remove(copyPath); err != nil {
		return "", err
	}
	if err := os.Rename(work, final); err != nil {
		return "", err
	}
	ok = true
	a.pruneCatalogBackups(prov)
	var packed int64
	for _, p := range m.Parts {
		packed += p.Size
	}
	a.Log.Info("catalog backup written", "provider", prov, "to", final, "size", packed)
	a.setCatalogBackupResult(prov, "Backed up "+now.Local().Format("2 Jan 2006 15:04")+": "+views.HumanSize(packed)+".")
	return final, nil
}

// pruneCatalogBackups keeps the newest backup.catalog_keep backups of a catalog, and removes
// leftovers of backups cut by a restart.
func (a *App) pruneCatalogBackups(prov string) {
	root := filepath.Join(a.Cfg.CatalogBackupDir(), prov)
	entries, _ := os.ReadDir(root)
	var names []string
	for _, e := range entries {
		switch {
		case !e.IsDir():
		case strings.HasSuffix(e.Name(), ".partial"):
			_ = os.RemoveAll(filepath.Join(root, e.Name()))
		default:
			if _, err := readManifest(filepath.Join(root, e.Name())); err == nil {
				names = append(names, e.Name())
			}
		}
	}
	keep := a.Cfg.Backup.CatalogKeep
	if keep <= 0 {
		keep = 1
	}
	sort.Strings(names)
	for len(names) > keep {
		_ = os.RemoveAll(filepath.Join(root, names[0]))
		names = names[1:]
	}
}

// autoBackUpCatalog backs up a catalog after an update, when automatic backups are on and its
// newest backup is older than a week.
func (a *App) autoBackUpCatalog(ctx context.Context, def catalogDef) {
	if ctx.Err() != nil || a.Repo.Setting(ctx, SettingCatalogBackupAuto, "") != "true" {
		return
	}
	if bs := a.catalogBackups(def.Provider); len(bs) > 0 && time.Since(bs[0].At) < catalogAutoBackupEvery {
		return
	}
	if _, err := a.backUpCatalog(ctx, def); err != nil && ctx.Err() == nil {
		a.Log.Warn("automatic catalog backup failed", "provider", def.Provider, "err", err)
		a.setCatalogBackupResult(def.Provider, "Automatic backup failed: "+err.Error())
	}
}

// restoreCatalog checks a backup and replaces the content of the catalog's meta DB with it
// (readers keep the old content until it commits), then restores its options and enables it.
func (a *App) restoreCatalog(ctx context.Context, def catalogDef, name string) error {
	prov := def.Provider
	dir := filepath.Join(a.Cfg.CatalogBackupDir(), prov, name)
	a.setCatalogPhase(prov, "Restoring: checking the backup…")
	m, err := prebuilt.FetchManifest(ctx, prebuilt.LocalClient(dir), prebuilt.LocalBase)
	if err != nil {
		return err
	}
	if m.Provider != prov {
		return fmt.Errorf("the backup is of %q", m.Provider)
	}
	migrations, err := store.MigrationFiles("meta")
	if err != nil {
		return err
	}
	if !slices.Contains(migrations, m.Schema) {
		return fmt.Errorf("the backup was written by a newer arrgo (schema %s): update arrgo", m.Schema)
	}
	// The decompressed copy, then the restore's write-ahead log, each take about its size.
	if free := freeBytes(a.Cfg.ConfigDir); free > 0 && free < 2*m.Size+(256<<20) {
		return fmt.Errorf("not enough free space: restoring needs about %s free (%s now)",
			views.HumanSize(2*m.Size), views.HumanSize(free))
	}
	a.Log.Info("catalog restore started", "provider", prov, "backup", name)
	tmp := a.Cfg.MetaPath(prov) + ".restore"
	defer func() {
		for _, f := range []string{tmp, tmp + "-wal", tmp + "-shm"} {
			_ = os.Remove(f)
		}
	}()
	err = prebuilt.Download(ctx, prebuilt.LocalClient(dir), prebuilt.LocalBase, m, tmp, func(done, total int64) {
		a.setCatalogPhase(prov, "Restoring: reading the backup "+views.HumanSize(done)+" of "+views.HumanSize(total))
		a.setCatalogProgress(prov, metanode.Progress{Stage: 1, Stages: 1, Label: "restore", Done: done, Total: total})
	})
	if err != nil {
		return err
	}
	a.setCatalogPhase(prov, "Restoring: installing the backup…")
	db := a.MetaDBs[prov]
	if err := prebuilt.Restore(ctx, db.W, tmp); err != nil {
		return fmt.Errorf("install: %w", err)
	}
	if err := store.Migrate(ctx, db.W, "meta"); err != nil {
		return err
	}
	_, _ = db.W.ExecContext(ctx, `PRAGMA wal_checkpoint(TRUNCATE)`)
	ctx = context.WithoutCancel(ctx) // the catalog is installed: its settings follow
	for k, v := range m.Filters {
		if slices.Contains(catalogOptionNames, k) {
			_ = a.Repo.SetSetting(ctx, catalogKey(prov, k), v)
		}
	}
	_ = a.Repo.SetSetting(ctx, catalogKey(prov, "error"), "")
	if err := a.Repo.SetSetting(ctx, catalogKey(prov, "enabled"), "true"); err != nil {
		return err
	}
	a.Log.Info("catalog restored", "provider", prov, "backup", name, "items", m.Items)
	a.setCatalogBackupResult(prov, "Restored the backup of "+m.BuiltAt.Local().Format("2 Jan 2006 15:04")+"; updating from there.")
	return nil
}

// catalogUpdateBlocked says why a restored catalog is not updated at once ("" = it is).
func (a *App) catalogUpdateBlocked(def catalogDef) string {
	if a.Repo.DebugLimit(context.Background()) > 0 {
		return "debug mode"
	}
	if def.NeedsKey {
		if _, src := a.tmdbKey(); src != TMDBKeySettings && src != TMDBKeyConfig {
			return "no TMDB key of your own"
		}
	}
	return ""
}

// moveAsideBroken renames a meta DB that does not open (and its -wal and -shm) to
// <name>.broken-<time>, so it can be looked at or deleted, and returns the new name.
func moveAsideBroken(path string) (string, error) {
	dst := path + ".broken-" + time.Now().Format(backupStamp)
	if err := os.Rename(path, dst); err != nil {
		return "", err
	}
	for _, suffix := range []string{"-wal", "-shm"} {
		if err := os.Rename(path+suffix, dst+suffix); err != nil && !errors.Is(err, os.ErrNotExist) {
			return dst, err
		}
	}
	return dst, nil
}

// recoverBrokenCatalogs runs at start-up for the catalogs moved aside because they did not
// open: the newest backup is restored, and the catalog updates itself from there. Without a
// backup the catalog gets an error, so it is not downloaded again until an admin asks.
func (a *App) recoverBrokenCatalogs(ctx context.Context) {
	for prov, moved := range a.brokenCatalogs {
		if bs := a.catalogBackups(prov); len(bs) > 0 {
			_ = a.Repo.SetSetting(ctx, catalogKey(prov, "error"), "")
			err := a.RestoreCatalog(prov, bs[0].Name)
			if err == nil {
				a.Log.Warn("damaged catalog: restoring its newest backup", "provider", prov, "backup", bs[0].Name)
				continue
			}
			a.Log.Error("damaged catalog: its backup could not be restored", "provider", prov, "err", err)
		}
		msg := "The catalog database was damaged and moved aside to " + filepath.Base(moved) +
			". Restore a backup in Settings → Backups, or index it again."
		_ = a.Repo.SetSetting(ctx, catalogKey(prov, "error"), msg)
	}
	a.brokenCatalogs = nil
}
