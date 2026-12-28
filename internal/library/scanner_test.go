package library

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/kit/load"
	"github.com/macklus/arrgo/internal/media"
	"github.com/macklus/arrgo/internal/media/movie"
	"github.com/macklus/arrgo/internal/search/quality"
	"github.com/macklus/arrgo/internal/store"
)

type fakeMeta struct{ lookups int }

func (f *fakeMeta) Available(core.MediaKind) bool { return true }
func (f *fakeMeta) Lookup(_ context.Context, q core.Query) ([]core.Entity, error) {
	f.lookups++
	if q.Text == "Arrival" {
		return []core.Entity{{Title: "Arrival", Year: 2016, IDs: map[string]string{"tmdb": "329865"}}}, nil
	}
	return nil, nil
}
func (f *fakeMeta) Get(_ context.Context, _ core.MediaKind, id string) (*core.Entity, error) {
	switch id {
	case "329865":
		return &core.Entity{Title: "Arrival", Year: 2016, IDs: map[string]string{"tmdb": "329865", "imdb": "tt2543164"}, Extra: map[string]string{"runtime": "116"}}, nil
	case "438631":
		return &core.Entity{Title: "Dune", Year: 2021, IDs: map[string]string{"tmdb": "438631"}}, nil
	}
	return nil, core.ErrNotFound
}

func write(t *testing.T, path string, size int) {
	t.Helper()
	os.MkdirAll(filepath.Dir(path), 0o755)
	b := make([]byte, size)
	for i := range b {
		b[i] = byte(len(path) + i)
	}
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestScanImportsExistingLibrary(t *testing.T) {
	ctx := context.Background()
	db, err := store.OpenMigrated(ctx, filepath.Join(t.TempDir(), "app.db"), "app")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	app := store.App{DB: db}
	root := t.TempDir()
	pid, _ := app.SaveProfile(ctx, store.Profile{Profile: quality.Profile{Name: "HD", Kind: "movie", Qualities: quality.VideoScale, Upgrades: true}})
	rid, _ := app.SaveRootFolder(ctx, store.RootFolder{Kind: core.KindMovie, Path: root, ProfileID: pid})
	rf, _ := app.RootFolder(ctx, rid)

	write(t, filepath.Join(root, "Dune (2021) {tmdb-438631}", "Dune (2021) [Bluray-1080p].mkv"), 3000)
	write(t, filepath.Join(root, "Arrival (2016)", "arrival.720p.web-dl.mkv"), 2000)
	write(t, filepath.Join(root, "Unknown Thing", "random.mkv"), 1000) // no year, no tags: unparseable
	write(t, filepath.Join(root, "Heat (1995)", "Heat.nfo"), 10)       // not media: ignored
	write(t, filepath.Join(root, "Heat (1995)", "Heat (1995).mkv"), 1500)

	var changed []int64
	meta := &fakeMeta{}
	s := &Scanner{App: app, Kinds: media.Registry{core.KindMovie: movie.Handler{}}, Meta: meta,
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Changed: func(_ context.Context, ids []int64) { changed = ids }}
	rep, err := s.ScanRoot(ctx, rf, "")
	if err != nil {
		t.Fatal(err)
	}
	if rep.Added != 4 || rep.Unmapped != 1 || rep.NewEntities != 3 || len(changed) != 3 {
		t.Fatalf("first scan: %s (changed %v)", rep, changed)
	}
	dune, err := app.EntityByProviderID(ctx, core.KindMovie, "tmdb", "438631")
	if err != nil || dune.Path != "Dune (2021) {tmdb-438631}" || app.BestQuality(ctx, dune.ID) != "Bluray-1080p" {
		t.Fatalf("dune: %+v %v", dune, err)
	}
	arrival, err := app.EntityByProviderID(ctx, core.KindMovie, "imdb", "tt2543164")
	if err != nil || arrival.Extra["runtime"] != "116" || app.BestQuality(ctx, arrival.ID) != "WEBDL-720p" {
		t.Fatalf("arrival resolved through the provider: %+v %v", arrival, err)
	}
	heats, _ := app.Entities(ctx, store.EntityFilter{Search: "Heat"})
	if len(heats) != 1 || heats[0].Year != 1995 || !app.HasFile(ctx, heats[0].ID) {
		t.Fatalf("heat created from its folder: %+v", heats)
	}
	if un, _ := app.FilesByStatus(ctx, "unmapped", 10); len(un) != 1 {
		t.Fatalf("unmapped files %v", un)
	}

	// Second scan: nothing changed.
	rep, _ = s.ScanRoot(ctx, rf, "")
	if rep.Unchanged != 4 || rep.Added+rep.Changed+rep.Removed != 0 {
		t.Fatalf("second scan: %s", rep)
	}

	// Move Arrival, delete Heat.
	os.MkdirAll(filepath.Join(root, "Arrival (2016) {tmdb-329865}"), 0o755)
	os.Rename(filepath.Join(root, "Arrival (2016)", "arrival.720p.web-dl.mkv"), filepath.Join(root, "Arrival (2016) {tmdb-329865}", "Arrival.mkv"))
	os.Remove(filepath.Join(root, "Heat (1995)", "Heat (1995).mkv"))
	rep, _ = s.ScanRoot(ctx, rf, "")
	if rep.Moved != 1 || rep.Removed != 1 {
		t.Fatalf("third scan: %s", rep)
	}
	if !app.HasFile(ctx, arrival.ID) || app.HasFile(ctx, heats[0].ID) {
		t.Fatal("arrival keeps its file after the move, heat is missing")
	}
	if missing, _ := app.FilesByStatus(ctx, "missing", 10); len(missing) != 1 {
		t.Fatalf("missing files %v", missing)
	}
	// The file comes back.
	write(t, filepath.Join(root, "Heat (1995)", "Heat (1995).mkv"), 1500)
	if rep, _ = s.ScanRoot(ctx, rf, "Heat (1995)"); rep.Added != 1 || !app.HasFile(ctx, heats[0].ID) {
		t.Fatalf("sub folder scan: %s", rep)
	}
}

// A scan shows in Active with its files done and to do, waits while the machine is busy, and
// leaves Active when it ends.
func TestScanActivityAndPause(t *testing.T) {
	ctx := context.Background()
	db, err := store.OpenMigrated(ctx, filepath.Join(t.TempDir(), "app.db"), "app")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	app := store.App{DB: db}
	root := t.TempDir()
	pid, _ := app.SaveProfile(ctx, store.Profile{Profile: quality.Profile{Name: "HD", Kind: "movie", Qualities: quality.VideoScale, Upgrades: true}})
	rid, _ := app.SaveRootFolder(ctx, store.RootFolder{Kind: core.KindMovie, Path: root, ProfileID: pid})
	rf, _ := app.RootFolder(ctx, rid)
	write(t, filepath.Join(root, "Heat (1995)", "Heat (1995).mkv"), 1500)
	write(t, filepath.Join(root, "Dune (2021) {tmdb-438631}", "Dune (2021).mkv"), 3000)

	var busy atomic.Bool
	busy.Store(true)
	guard := &load.Guard{Limits: load.Limits{Enabled: true, CPU: 60}, Every: time.Millisecond,
		Read: func() load.Reading {
			if busy.Load() {
				return load.Reading{PSI: true, CPU: 95, FreeMB: -1}
			}
			return load.Reading{PSI: true, FreeMB: -1}
		}}
	s := &Scanner{App: app, Kinds: media.Registry{core.KindMovie: movie.Handler{}}, Meta: &fakeMeta{}, Guard: guard,
		Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	done := make(chan Report, 1)
	go func() { rep, _ := s.ScanRoot(ctx, rf, ""); done <- rep }()

	deadline := time.Now().Add(5 * time.Second)
	for {
		// Paused already while listing the folders (Total not known yet).
		if a := s.Active(); len(a) == 1 && a[0].Root == root && a[0].Total == 0 && a[0].Done == 0 && !a[0].Probing {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("activity while paused: %+v", s.Active())
		}
		time.Sleep(5 * time.Millisecond)
	}
	select {
	case <-done:
		t.Fatal("the scan went on while the machine was busy")
	case <-time.After(50 * time.Millisecond):
	}
	busy.Store(false)
	select {
	case rep := <-done:
		if rep.Added != 2 {
			t.Fatalf("scan: %s", rep)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the scan did not go on once the machine was quiet")
	}
	if a := s.Active(); len(a) != 0 {
		t.Fatalf("activity after the scan: %+v", a)
	}
}

// With the administrator's pattern "{year}/{title}", every movie of a year shares a folder:
// each file is still its own movie, with the year the folder says.
func TestScanByPattern(t *testing.T) {
	ctx := context.Background()
	db, err := store.OpenMigrated(ctx, filepath.Join(t.TempDir(), "app.db"), "app")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	app := store.App{DB: db}
	root := t.TempDir()
	pid, _ := app.SaveProfile(ctx, store.Profile{Profile: quality.Profile{Name: "HD", Kind: "movie", Qualities: quality.VideoScale, Upgrades: true}})
	rid, _ := app.SaveRootFolder(ctx, store.RootFolder{Kind: core.KindMovie, Path: root, ProfileID: pid})
	rf, _ := app.RootFolder(ctx, rid)
	write(t, filepath.Join(root, "2016", "Arrival.mkv"), 2000)
	write(t, filepath.Join(root, "2016", "Moonlight.mkv"), 2100)
	write(t, filepath.Join(root, "2021", "Dune.mkv"), 2200)
	h := movie.Handler{Naming: func(core.MediaKind) string { return "{year}/{title}" }}
	s := &Scanner{App: app, Kinds: media.Registry{core.KindMovie: h}, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	rep, err := s.ScanRoot(ctx, rf, "")
	if err != nil {
		t.Fatal(err)
	}
	if rep.Added != 3 || rep.NewEntities != 3 {
		t.Fatalf("report %+v", rep)
	}
	ents, _ := app.Entities(ctx, store.EntityFilter{Kind: core.KindMovie, ParentID: -1})
	got := map[string]string{}
	for _, e := range ents {
		got[e.Title] = fmt.Sprintf("%d %s", e.Year, e.Path)
	}
	if got["Arrival"] != "2016 2016" || got["Moonlight"] != "2016 2016" || got["Dune"] != "2021 2021" {
		t.Fatalf("entities %v", got)
	}
}

// A scan can explore only the first N new items (folders, in path order): the others are
// left for the next scan, which goes on with them. The changes are handed on in batches, and
// what a scan recorded is handed on even when it stops early.
func TestScanLimitAndBatches(t *testing.T) {
	ctx := context.Background()
	db, err := store.OpenMigrated(ctx, filepath.Join(t.TempDir(), "app.db"), "app")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	app := store.App{DB: db}
	root := t.TempDir()
	pid, _ := app.SaveProfile(ctx, store.Profile{Profile: quality.Profile{Name: "HD", Kind: "movie", Qualities: quality.VideoScale, Upgrades: true}})
	rid, _ := app.SaveRootFolder(ctx, store.RootFolder{Kind: core.KindMovie, Path: root, ProfileID: pid})
	rf, _ := app.RootFolder(ctx, rid)
	for i := 0; i < 5; i++ {
		write(t, filepath.Join(root, fmt.Sprintf("Movie %d (20%02d)", i, i+10), fmt.Sprintf("Movie %d (20%02d).mkv", i, i+10)), 1000+i)
	}
	var calls, handed int
	s := &Scanner{App: app, Kinds: media.Registry{core.KindMovie: movie.Handler{}}, Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Changed: func(_ context.Context, ids []int64) { calls++; handed += len(ids) }}
	rep, err := s.ScanRootLimit(ctx, rf, "", 2)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Added != 2 || rep.LeftItems != 3 || rep.Left != 3 || app.CountFilesInRoot(ctx, rid) != 2 {
		t.Fatalf("limited scan: %+v, %d files", rep, app.CountFilesInRoot(ctx, rid))
	}
	if !strings.Contains(rep.String(), "3 more items (3 files) left for the next scan") {
		t.Fatalf("report: %s", rep)
	}
	rep, _ = s.ScanRootLimit(ctx, rf, "", 0)
	if rep.Added != 3 || rep.Unchanged != 2 || rep.LeftItems != 0 || handed != 5 {
		t.Fatalf("next scan: %+v, handed %d", rep, handed)
	}
}
