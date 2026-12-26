package library

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/media"
	"github.com/macklus/arrgo/internal/media/game"
	"github.com/macklus/arrgo/internal/media/movie"
	"github.com/macklus/arrgo/internal/store"
)

type safety struct {
	ctx     context.Context
	app     store.App
	s       *Scanner
	root    string
	rf      store.RootFolder
	changed [][]int64
}

func newSafety(t *testing.T, kind core.MediaKind, root string) *safety {
	t.Helper()
	ctx := context.Background()
	db, err := store.OpenMigrated(ctx, filepath.Join(t.TempDir(), "app.db"), "app")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	app := store.App{DB: db}
	if root == "" {
		root = t.TempDir()
	}
	rid, _ := app.SaveRootFolder(ctx, store.RootFolder{Kind: kind, Path: root})
	rf, _ := app.RootFolder(ctx, rid)
	v := &safety{ctx: ctx, app: app, root: root, rf: rf}
	v.s = &Scanner{App: app, Kinds: media.Registry{core.KindMovie: movie.Handler{}, core.KindGame: game.Handler{}},
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Changed: func(_ context.Context, ids []int64) { v.changed = append(v.changed, ids) }}
	return v
}

func (v *safety) scan(t *testing.T, sub string) Report {
	t.Helper()
	rep, err := v.s.ScanRoot(v.ctx, v.rf, sub)
	if err != nil {
		t.Fatal(err)
	}
	return rep
}

func (v *safety) file(t *testing.T, rel string) store.LibraryFile {
	t.Helper()
	f, err := v.app.FileByPath(v.ctx, v.rf.ID, rel)
	if err != nil {
		t.Fatalf("%s: %v", rel, err)
	}
	return f
}

// A disk that is not mounted (an empty folder, or no folder) is not a library whose files were
// all deleted: nothing is marked missing and nothing is searched again.
func TestScanUnmountedRoot(t *testing.T) {
	v := newSafety(t, core.KindMovie, "")
	write(t, filepath.Join(v.root, "Heat (1995)", "Heat (1995).mkv"), 1500)
	write(t, filepath.Join(v.root, "Arrival (2016)", "Arrival (2016).mkv"), 1600)
	v.scan(t, "")
	v.changed = nil

	os.RemoveAll(filepath.Join(v.root, "Heat (1995)"))
	os.RemoveAll(filepath.Join(v.root, "Arrival (2016)"))
	if _, err := v.s.ScanRoot(v.ctx, v.rf, ""); err == nil {
		t.Fatal("an empty root folder with recorded files must not be scanned")
	}
	if last := v.s.Last()[v.rf.ID]; !strings.Contains(last.String(), "is its disk mounted?") {
		t.Fatalf("last report %q", last.String())
	}
	if _, err := v.s.ScanRoot(v.ctx, v.rf, "Heat (1995)"); err == nil {
		t.Fatal("nor a sub folder of it")
	}
	os.Remove(v.root)
	if _, err := v.s.ScanRoot(v.ctx, v.rf, ""); err == nil {
		t.Fatal("a root folder that is gone must not be scanned")
	}
	if f := v.file(t, "Heat (1995)/Heat (1995).mkv"); f.Status != "matched" || len(v.changed) > 0 {
		t.Fatalf("file %s, changed %v", f.Status, v.changed)
	}
}

// A folder that cannot be read keeps its files as they were.
func TestScanUnreadableFolder(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads everything")
	}
	v := newSafety(t, core.KindMovie, "")
	write(t, filepath.Join(v.root, "Heat (1995)", "Heat (1995).mkv"), 1500)
	write(t, filepath.Join(v.root, "Arrival (2016)", "Arrival (2016).mkv"), 1600)
	v.scan(t, "")
	dir := filepath.Join(v.root, "Heat (1995)")
	os.Chmod(dir, 0)
	defer os.Chmod(dir, 0o755)
	rep := v.scan(t, "")
	if rep.Removed != 0 || rep.Unreadable != 1 || v.file(t, "Heat (1995)/Heat (1995).mkv").Status != "matched" {
		t.Fatalf("report %+v", rep)
	}
}

// Libraries spread over disks with symbolic links are read through them, the root folder too.
func TestScanFollowsLinks(t *testing.T) {
	base := t.TempDir()
	real, disk2 := filepath.Join(base, "real"), filepath.Join(base, "disk2")
	write(t, filepath.Join(real, "Heat (1995)", "Heat (1995).mkv"), 1500)
	write(t, filepath.Join(disk2, "Arrival (2016)", "Arrival (2016).mkv"), 1600)
	os.Symlink(filepath.Join(disk2, "Arrival (2016)"), filepath.Join(real, "Arrival (2016)"))
	os.Symlink(real, filepath.Join(real, "Heat (1995)", "loop")) // a loop is walked once
	link := filepath.Join(base, "movies")
	os.Symlink(real, link)
	v := newSafety(t, core.KindMovie, link)
	if rep := v.scan(t, ""); rep.Added != 2 || rep.NewEntities != 2 {
		t.Fatalf("report %+v", rep)
	}
	// The second disk goes away: its link is broken, its files stay recorded.
	os.Rename(disk2, disk2+".off")
	if rep := v.scan(t, ""); rep.Removed != 0 || v.file(t, "Arrival (2016)/Arrival (2016).mkv").Status != "matched" {
		t.Fatalf("report %+v", rep)
	}
}

// A file keeps the item it was matched to (by hand too) when it changes or comes back, and a
// file moved between two partial scans keeps it as well.
func TestScanKeepsItems(t *testing.T) {
	v := newSafety(t, core.KindMovie, "")
	write(t, filepath.Join(v.root, "Heat (1995)", "Heat (1995).mkv"), 1500)
	write(t, filepath.Join(v.root, "Misc", "film.mkv"), 1700)
	v.scan(t, "")
	heat := v.file(t, "Heat (1995)/Heat (1995).mkv")
	// Assigned by hand to Heat (as the Unmapped files page does).
	misc := v.file(t, "Misc/film.mkv")
	misc.EntityID, misc.Status = heat.EntityID, "matched"
	v.app.UpsertFile(v.ctx, misc)

	write(t, filepath.Join(v.root, "Misc", "film.mkv"), 1800) // its tags edited
	if rep := v.scan(t, ""); rep.Changed != 1 {
		t.Fatalf("report %+v", rep)
	}
	if f := v.file(t, "Misc/film.mkv"); f.EntityID != heat.EntityID || f.Status != "matched" {
		t.Fatalf("changed file %+v", f)
	}
	// Gone and back.
	os.Rename(filepath.Join(v.root, "Misc", "film.mkv"), filepath.Join(v.root, "film.bak"))
	v.scan(t, "")
	os.Rename(filepath.Join(v.root, "film.bak"), filepath.Join(v.root, "Misc", "film.mkv"))
	v.scan(t, "")
	if f := v.file(t, "Misc/film.mkv"); f.EntityID != heat.EntityID || f.Status != "matched" {
		t.Fatalf("file back %+v", f)
	}
	// Moved to another folder, each folder scanned on its own (as the file watcher does).
	os.MkdirAll(filepath.Join(v.root, "Other"), 0o755)
	os.Rename(filepath.Join(v.root, "Misc", "film.mkv"), filepath.Join(v.root, "Other", "film.mkv"))
	v.scan(t, "Misc")
	if f := v.file(t, "Misc/film.mkv"); f.Status != "missing" {
		t.Fatalf("left file %+v", f)
	}
	if rep := v.scan(t, "Other"); rep.Moved != 1 {
		t.Fatalf("report %+v", rep)
	}
	if f := v.file(t, "Other/film.mkv"); f.EntityID != heat.EntityID || f.Status != "matched" {
		t.Fatalf("moved file %+v", f)
	}
}

// Each kind takes its own files: games all of theirs, movies every video but samples. A file
// that stops counting (a sample) is dropped, not reported missing.
func TestScanFilesOfTheKind(t *testing.T) {
	v := newSafety(t, core.KindGame, "")
	write(t, filepath.Join(v.root, "Nintendo Switch", "Hollow Knight (2017)", "Hollow Knight.nsp"), 1500)
	if rep := v.scan(t, ""); rep.Added != 1 {
		t.Fatalf("games: %+v", rep)
	}
	m := newSafety(t, core.KindMovie, "")
	write(t, filepath.Join(m.root, "Heat (1995)", "Heat (1995).webm"), 1500)
	write(t, filepath.Join(m.root, "Heat (1995)", "sample.mkv"), 100)
	if rep := m.scan(t, ""); rep.Added != 1 {
		t.Fatalf("movies: %+v", rep)
	}
	m.app.UpsertFile(m.ctx, store.LibraryFile{RootID: m.rf.ID, RelPath: "Heat (1995)/sample.mkv", Size: 100, MTime: 1})
	if rep := m.scan(t, ""); rep.Removed != 0 {
		t.Fatalf("sample reported missing: %+v", rep)
	}
	if _, err := m.app.FileByPath(m.ctx, m.rf.ID, "Heat (1995)/sample.mkv"); err == nil {
		t.Fatal("the sample's row must be dropped")
	}
}
