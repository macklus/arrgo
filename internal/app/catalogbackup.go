package app

import (
	"context"
	"database/sql"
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

	"github.com/macklus/arrgo/internal/catalog/metadb"
	"github.com/macklus/arrgo/internal/catalog/metanode"
	"github.com/macklus/arrgo/internal/catalog/prebuilt"
	"github.com/macklus/arrgo/internal/store"
	"github.com/macklus/arrgo/internal/web/views"
)

// Local catalog backups: a catalog's meta DB copied while in use (VACUUM INTO), compressed
// with zstd into <catalog_dir>/<provider>/<time>/ with a manifest, in the prebuilt catalogs'
// format. The sync state (last_sync, the dump or dataset read, the changes day) lives inside
// the meta DB, so a restored catalog updates itself from the moment it was backed up instead
// of downloading everything again.
//
// A catalog database is only metadata: a backup carries nothing of the app (no settings, no
// options), and importing one (a backup, or a plain meta-<provider>.db dropped in the
// provider's folder) only replaces the catalog's content. Whether the catalog is enabled and
// its options stay as the owner set them.

// SettingCatalogBackupAuto turns on a backup of each catalog after its updates, at most weekly.
const SettingCatalogBackupAuto = "catalog.backup_auto"

// catalogAutoBackupEvery is the least time between two automatic backups of a catalog.
const catalogAutoBackupEvery = 7 * 24 * time.Hour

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
		row := views.CatalogBackupRow{Catalog: c, Message: a.Repo.Setting(ctx, catalogKey(c.Provider, "backup_result"), ""),
			Folder: filepath.Join(out.Dir, c.Provider)}
		row.Backups = a.catalogBackups(c.Provider)
		out.Rows = append(out.Rows, row)
	}
	return out
}

// catalogBackups lists what can be imported into a catalog, newest first: its complete
// backups and the database files dropped in its folder.
func (a *App) catalogBackups(prov string) []views.CatalogBackup {
	dir := filepath.Join(a.Cfg.CatalogBackupDir(), prov)
	entries, _ := os.ReadDir(dir)
	var out []views.CatalogBackup
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".db") {
			out = append(out, a.catalogFile(prov, filepath.Join(dir, e.Name())))
			continue
		}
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
	sort.Slice(out, func(i, j int) bool { return out[i].At.After(out[j].At) })
	return out
}

// catalogFile describes a database file dropped in a catalog's folder, and why it cannot be
// imported (Problem) when it is not a database of that provider this arrgo can read.
func (a *App) catalogFile(prov, path string) views.CatalogBackup {
	b := views.CatalogBackup{Name: filepath.Base(path), File: true}
	if st, err := os.Stat(path); err == nil {
		b.At, b.Size, b.Packed = st.ModTime(), st.Size(), st.Size()
	}
	f, err := inspectCatalogFile(path)
	switch {
	case err != nil:
		b.Problem = "not a catalog database"
	case f.provider != "" && f.provider != prov:
		b.Problem = "a database of " + f.provider
	case !f.schemaKnown:
		b.Problem = "written by a newer arrgo: update arrgo"
	case f.lastSync == 0:
		b.Problem = "its first indexing never finished"
	default:
		b.LastSync = time.Unix(f.lastSync, 0)
	}
	return b
}

type catalogFileInfo struct {
	provider    string // "" in databases older than the provider stamp
	lastSync    int64
	schemaKnown bool
}

// inspectCatalogFile reads, without changing it, what a catalog database file says of itself.
func inspectCatalogFile(path string) (catalogFileInfo, error) {
	var f catalogFileInfo
	db, err := sql.Open(store.Driver, "file:"+path+"?mode=ro&_pragma=busy_timeout(5000)")
	if err != nil {
		return f, err
	}
	defer db.Close()
	var schema string
	if err := db.QueryRow(`SELECT version FROM schema_migrations ORDER BY version DESC LIMIT 1`).Scan(&schema); err != nil {
		return f, err
	}
	var one int
	if err := db.QueryRow(`SELECT 1 FROM entities LIMIT 1`).Scan(&one); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return f, err
	}
	state := func(key string) string {
		var v string
		db.QueryRow(`SELECT value FROM meta_state WHERE key = ?`, key).Scan(&v)
		return v
	}
	f.provider = state(metadb.StateProvider)
	f.lastSync, _ = strconv.ParseInt(state("last_sync"), 10, 64)
	migrations, err := store.MigrationFiles("meta")
	if err != nil {
		return f, err
	}
	f.schemaKnown = slices.Contains(migrations, schema)
	return f, nil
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

// RestoreCatalog replaces a catalog's content with one of its backups or database files in the
// background; an enabled catalog then updates itself from the moment it was backed up.
func (a *App) RestoreCatalog(prov, name string) error {
	i := slices.IndexFunc(a.catalogBackups(prov), func(b views.CatalogBackup) bool { return b.Name == name })
	if i < 0 {
		return errors.New("no such backup")
	}
	if p := a.catalogBackups(prov)[i].Problem; p != "" {
		return errors.New("it cannot be imported: " + p)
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
	migrations, err := store.MigrationFiles("meta")
	if err != nil || len(migrations) == 0 {
		return "", fmt.Errorf("meta migrations: %v", err)
	}
	m, err := prebuilt.PackWith(copyPath, work, "meta-"+prov+".db.zst.", prebuilt.Manifest{Provider: prov,
		Schema: migrations[len(migrations)-1], BuiltAt: now, LastSync: lastSync, Items: items},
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

// restoreCatalog checks a backup (or a database file) and replaces the content of the catalog's
// meta DB with it; readers keep the old content until it commits. Nothing of the app changes:
// the catalog stays enabled or not, with its options.
func (a *App) restoreCatalog(ctx context.Context, def catalogDef, name string) error {
	prov := def.Provider
	src := filepath.Join(a.Cfg.CatalogBackupDir(), prov, name)
	a.setCatalogPhase(prov, "Importing: checking "+name+"…")
	var from string // what the message says was imported
	if strings.HasSuffix(name, ".db") {
		b := a.catalogFile(prov, src)
		if b.Problem != "" {
			return errors.New(name + " cannot be imported: " + b.Problem)
		}
		// The restore's write-ahead log takes about the database's size.
		if free := freeBytes(a.Cfg.MetaDir()); free > 0 && free < b.Size+(256<<20) {
			return fmt.Errorf("not enough free space: importing needs about %s free (%s now)", views.HumanSize(b.Size), views.HumanSize(free))
		}
		a.Log.Info("catalog import started", "provider", prov, "file", name)
		if err := a.installCatalogDB(ctx, prov, src); err != nil {
			return err
		}
		from = name
	} else {
		m, err := prebuilt.FetchManifest(ctx, prebuilt.LocalClient(src), prebuilt.LocalBase)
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
		if free := freeBytes(a.Cfg.MetaDir()); free > 0 && free < 2*m.Size+(256<<20) {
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
		err = prebuilt.Download(ctx, prebuilt.LocalClient(src), prebuilt.LocalBase, m, tmp, func(done, total int64) {
			a.setCatalogPhase(prov, "Importing: reading the backup "+views.HumanSize(done)+" of "+views.HumanSize(total))
			a.setCatalogProgress(prov, metanode.Progress{Stage: 1, Stages: 1, Label: "restore", Done: done, Total: total})
		})
		if err != nil {
			return err
		}
		if err := a.installCatalogDB(ctx, prov, tmp); err != nil {
			return err
		}
		from = "the backup of " + m.BuiltAt.Local().Format("2 Jan 2006 15:04")
	}
	// The catalog's last error was about its old content.
	_ = a.Repo.SetSetting(context.WithoutCancel(ctx), catalogKey(prov, "error"), "")
	a.Log.Info("catalog imported", "provider", prov, "from", name)
	msg := "Imported " + from + "; updating from there."
	if !a.CatalogEnabled(prov) {
		msg = "Imported " + from + ". The catalog is off: its titles are used, and it updates itself from there once you turn it on in Media providers."
	}
	a.setCatalogBackupResult(prov, msg)
	return nil
}

// installCatalogDB replaces the content of a catalog's open meta DB with the database file src.
func (a *App) installCatalogDB(ctx context.Context, prov, src string) error {
	a.setCatalogPhase(prov, "Importing: installing…")
	db := a.MetaDBs[prov]
	if err := prebuilt.Restore(ctx, db.W, src); err != nil {
		return fmt.Errorf("install: %w", err)
	}
	if err := store.Migrate(ctx, db.W, "meta"); err != nil {
		return err
	}
	if db.State(ctx, metadb.StateProvider) == "" { // older than the provider stamp
		_ = db.SetState(ctx, metadb.StateProvider, prov)
	}
	_, _ = db.W.ExecContext(ctx, `PRAGMA wal_checkpoint(TRUNCATE)`)
	return nil
}

// catalogUpdateBlocked says why a restored catalog is not updated at once ("" = it is).
func (a *App) catalogUpdateBlocked(def catalogDef) string {
	if !a.CatalogEnabled(def.Provider) {
		return "turned off"
	}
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
// open: the newest backup (or database file) that can be imported is, and an enabled catalog
// updates itself from there. Without a
// backup the catalog gets an error, so it is not downloaded again until an admin asks.
func (a *App) recoverBrokenCatalogs(ctx context.Context) {
	for prov, moved := range a.brokenCatalogs {
		bs := a.catalogBackups(prov)
		if i := slices.IndexFunc(bs, func(b views.CatalogBackup) bool { return b.Problem == "" }); i >= 0 {
			_ = a.Repo.SetSetting(ctx, catalogKey(prov, "error"), "")
			err := a.RestoreCatalog(prov, bs[i].Name)
			if err == nil {
				a.Log.Warn("damaged catalog: restoring its newest backup", "provider", prov, "backup", bs[i].Name)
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
