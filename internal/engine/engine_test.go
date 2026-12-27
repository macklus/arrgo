package engine

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/download"
	"github.com/macklus/arrgo/internal/engine/unpack"
	"github.com/macklus/arrgo/internal/kit/events"
	"github.com/macklus/arrgo/internal/media"
	"github.com/macklus/arrgo/internal/media/movie"
	"github.com/macklus/arrgo/internal/media/parse"
	"github.com/macklus/arrgo/internal/media/tv"
	"github.com/macklus/arrgo/internal/search/quality"
	"github.com/macklus/arrgo/internal/store"
)

// fakeClient "downloads" instantly by writing a file named after the release.
type fakeClient struct {
	mu       sync.Mutex
	dir      string
	added    []string
	empty    map[string]bool // releases that produce an empty file (fail at verify)
	rar      map[string]bool // releases delivered as a RAR archive
	pieces   map[string]bool // releases delivered as a video cut in byte pieces (.mkv.001…)
	waiting  string          // Status says the client holds the download on purpose
	seedDone bool
	seeding  time.Duration
	removed  []string
	hidden   int // Status calls answering "not found" right after Add (the client registers it late)
}

func (f *fakeClient) Name() string { return "fake" }
func (f *fakeClient) Handles(ref core.SourceRef) bool {
	return strings.HasPrefix(string(ref), "magnet:")
}
func (f *fakeClient) Add(_ context.Context, r core.Release) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.added = append(f.added, r.Title)
	dir := filepath.Join(f.dir, r.Title)
	os.MkdirAll(dir, 0o755)
	data := []byte("video data")
	if f.empty[r.Title] {
		data = nil
	}
	if strings.Contains(r.Title, ".S01.") { // a season pack: one file per episode (E02E03 together)
		for _, n := range []string{"S01E01", "S01E02E03", "S01E04"} {
			os.WriteFile(filepath.Join(dir, strings.Replace(r.Title, ".S01.", "."+n+".", 1)+".mkv"), []byte(n), 0o644)
		}
		return r.Title, nil
	}
	if f.pieces[r.Title] {
		os.WriteFile(filepath.Join(dir, r.Title+".mkv.001"), []byte("video "), 0o644)
		os.WriteFile(filepath.Join(dir, r.Title+".mkv.002"), []byte("data"), 0o644)
		return r.Title, nil
	}
	if f.rar[r.Title] {
		unpack.WriteStoredRAR(filepath.Join(dir, r.Title+".rar"), map[string][]byte{r.Title + ".mkv": data})
		os.WriteFile(filepath.Join(dir, r.Title+".nfo"), []byte("info"), 0o644)
		return r.Title, nil
	}
	os.WriteFile(filepath.Join(dir, r.Title+".mkv"), data, 0o644)
	return r.Title, nil
}
func (f *fakeClient) Status(_ context.Context, ref string) (core.Progress, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.hidden > 0 {
		f.hidden--
		return core.Progress{}, core.ErrNotFound
	}
	for _, r := range f.removed {
		if r == ref {
			return core.Progress{}, core.ErrNotFound
		}
	}
	if f.waiting != "" {
		return core.Progress{Waiting: true, Message: f.waiting, Percent: 40}, nil
	}
	return core.Progress{Done: true, Percent: 100, Path: filepath.Join(f.dir, ref), SeedDone: f.seedDone, Seeding: f.seeding}, nil
}
func (f *fakeClient) Remove(_ context.Context, ref string, _ bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.removed = append(f.removed, ref)
	return nil
}

type queue struct {
	mu    sync.Mutex
	paths []string
}

func (q *queue) Queue(p ...string) { q.mu.Lock(); q.paths = append(q.paths, p...); q.mu.Unlock() }

type env struct {
	e      *Engine
	client *fakeClient
	media  *queue
	root   string
	data   string
}

func setup(t *testing.T) *env {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	appDB, err := store.OpenMigrated(ctx, filepath.Join(dir, "app.db"), "app")
	if err != nil {
		t.Fatal(err)
	}
	idxDB, err := store.OpenMigrated(ctx, filepath.Join(dir, "index.db"), "index")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { appDB.Close(); idxDB.Close() })
	app := store.App{DB: appDB}
	data := filepath.Join(dir, "data")
	root := filepath.Join(data, "media", "movies")
	os.MkdirAll(root, 0o755)
	pid, err := app.SaveProfile(ctx, store.Profile{Profile: quality.Profile{Name: "HD", Kind: "movie",
		Qualities: []string{"WEBDL-720p", "WEBDL-1080p", "Bluray-1080p"}, Upgrades: true}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.SaveRootFolder(ctx, store.RootFolder{Kind: core.KindMovie, Path: root, ProfileID: pid}); err != nil {
		t.Fatal(err)
	}
	client := &fakeClient{dir: filepath.Join(data, "downloads"), empty: map[string]bool{}, rar: map[string]bool{}, pieces: map[string]bool{}}
	q := &queue{}
	tvRoot := filepath.Join(data, "media", "tv")
	os.MkdirAll(tvRoot, 0o755)
	tvp, _ := app.SaveProfile(ctx, store.Profile{Profile: quality.Profile{Name: "TV", Kind: "tv",
		Qualities: []string{"HDTV-720p", "WEBDL-720p", "WEBDL-1080p"}, Upgrades: true}})
	app.SaveRootFolder(ctx, store.RootFolder{Kind: core.KindTV, Path: tvRoot, ProfileID: tvp})
	e := &Engine{App: app, Index: store.Index{DB: idxDB}, Kinds: media.Registry{core.KindMovie: movie.Handler{}, core.KindTV: tv.Handler{}},
		Router: func() *download.Router { return &download.Router{Clients: []core.Downloader{client}} },
		Media:  q, Events: events.New(), Log: slog.New(slog.NewTextHandler(io.Discard, nil)), DataDir: data}
	return &env{e: e, client: client, media: q, root: root, data: data}
}

func (v *env) index(t *testing.T, titles ...string) {
	t.Helper()
	var items []core.Item
	for _, ti := range titles {
		p, _ := parse.Movie(ti)
		items = append(items, core.Item{SourceID: 1, GUID: ti, Title: ti, Ref: core.SourceRef("magnet:?" + ti), Size: 1 << 30,
			PublishedAt: time.Now(), Parsed: p})
	}
	if _, err := v.e.Index.UpsertParsed(context.Background(), items, parse.Version); err != nil {
		t.Fatal(err)
	}
}

// waitJob ticks the engine until the entity's latest job reaches a final state.
func (v *env) waitJob(t *testing.T, entityID int64) store.JobRow {
	t.Helper()
	ctx := context.Background()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		v.e.Tick(ctx)
		jobs, _ := v.e.App.JobsForEntity(ctx, entityID)
		if len(jobs) > 0 && jobs[0].State == core.StateImported && !v.e.isBusy(jobs[0].ID) {
			return jobs[0]
		}
		time.Sleep(20 * time.Millisecond)
	}
	jobs, _ := v.e.App.JobsForEntity(ctx, entityID)
	t.Fatalf("job did not finish: %+v", jobs)
	return store.JobRow{}
}

func TestAddSearchDownloadImport(t *testing.T) {
	v := setup(t)
	ctx := context.Background()
	v.index(t, "Arrival.2016.720p.WEB-DL-GRP", "Arrival.2016.1080p.WEB-DL-GRP", "Other.Movie.2016.1080p.WEB-DL-GRP")
	id, err := v.e.Add(ctx, core.Entity{Kind: core.KindMovie, Title: "Arrival", Year: 2016, Monitored: true,
		IDs: map[string]string{"tmdb": "329865"}}, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := v.e.SearchEntity(ctx, id, false); err != nil {
		t.Fatal(err)
	}
	if len(v.client.added) != 1 || v.client.added[0] != "Arrival.2016.1080p.WEB-DL-GRP" {
		t.Fatalf("grabbed %v", v.client.added)
	}
	j := v.waitJob(t, id)
	want := filepath.Join(v.root, "Arrival (2016) {tmdb-329865}", "Arrival (2016) [WEBDL-1080p].mkv")
	if len(j.Imported) != 1 || j.Imported[0] != want {
		t.Fatalf("imported %v", j.Imported)
	}
	if !sameFile(want, filepath.Join(v.client.dir, "Arrival.2016.1080p.WEB-DL-GRP", "Arrival.2016.1080p.WEB-DL-GRP.mkv")) {
		t.Fatal("import should hardlink on the same filesystem")
	}
	if !v.e.App.HasFile(ctx, id) || v.e.App.BestQuality(ctx, id) != "WEBDL-1080p" {
		t.Fatal("library file not recorded")
	}
	if len(v.media.paths) != 1 {
		t.Fatalf("media servers not queued: %v", v.media.paths)
	}
	hist, _ := v.e.App.History(ctx, id, 10, 0)
	events := []string{}
	for _, h := range hist {
		events = append(events, h.Event)
	}
	if strings.Join(events, ",") != "imported,grabbed,added" {
		t.Fatalf("history %v", events)
	}
	ent, _ := v.e.App.Entity(ctx, id)
	if ent.Path != "Arrival (2016) {tmdb-329865}" {
		t.Fatalf("entity path %q", ent.Path)
	}
}

func TestFailureBlocklistsAndTriesNext(t *testing.T) {
	v := setup(t)
	ctx := context.Background()
	v.client.empty["Dune.2021.1080p.WEB-DL-BAD"] = true
	v.index(t, "Dune.2021.1080p.WEB-DL-BAD", "Dune.2021.720p.WEB-DL-GOOD")
	id, _ := v.e.Add(ctx, core.Entity{Kind: core.KindMovie, Title: "Dune", Year: 2021, Monitored: true}, false)
	v.e.SearchEntity(ctx, id, false)
	j := v.waitJob(t, id)
	if j.Release.Title != "Dune.2021.720p.WEB-DL-GOOD" {
		t.Fatalf("final release %q", j.Release.Title)
	}
	if !v.e.App.Blocked(ctx, 1, "Dune.2021.1080p.WEB-DL-BAD", "") {
		t.Fatal("the failed release must be blocklisted")
	}
	if len(v.client.removed) == 0 || v.client.removed[0] != "Dune.2021.1080p.WEB-DL-BAD" {
		t.Fatalf("failed download not removed: %v", v.client.removed)
	}
}

func TestUpgradeRecyclesOldFile(t *testing.T) {
	v := setup(t)
	ctx := context.Background()
	v.index(t, "Heat.1995.720p.WEB-DL-GRP")
	id, _ := v.e.Add(ctx, core.Entity{Kind: core.KindMovie, Title: "Heat", Year: 1995, Monitored: true}, false)
	v.e.SearchEntity(ctx, id, false)
	first := v.waitJob(t, id)
	// A trailer next to the movie (found by a scan) is not part of what the upgrade replaces.
	have, _ := v.e.App.FilesForEntity(ctx, id)
	trailerRel := filepath.Join(filepath.Dir(have[0].RelPath), "Trailers", "Heat - Official.mkv")
	trailer := filepath.Join(filepath.Dir(filepath.Dir(first.Imported[0])), trailerRel)
	os.MkdirAll(filepath.Dir(trailer), 0o755)
	os.WriteFile(trailer, []byte("trailer"), 0o644)
	v.e.App.UpsertFile(ctx, store.LibraryFile{RootID: have[0].RootID, RelPath: trailerRel, Size: 7, MTime: 1, EntityID: id, Status: "matched"})
	// A better release shows up: RSS sync grabs the upgrade.
	v.index(t, "Heat.1995.1080p.BluRay-GRP")
	items, _ := v.e.Index.Recent(ctx, 0, 1)
	v.e.RSSSync(ctx, items)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && v.e.App.BestQuality(ctx, id) != "Bluray-1080p" {
		v.e.Tick(ctx)
		time.Sleep(20 * time.Millisecond)
	}
	if q := v.e.App.BestQuality(ctx, id); q != "Bluray-1080p" {
		t.Fatalf("quality after upgrade %q", q)
	}
	if _, err := os.Stat(first.Imported[0]); !os.IsNotExist(err) {
		t.Fatal("the old file should be gone from the library")
	}
	recycled, _ := filepath.Glob(filepath.Join(v.data, ".recycle", "*", "*.mkv"))
	if len(recycled) != 1 {
		t.Fatalf("recycle bin: %v", recycled)
	}
	files, _ := v.e.App.FilesForEntity(ctx, id)
	if len(files) != 2 {
		t.Fatalf("library files %d", len(files))
	}
	if _, err := os.Stat(trailer); err != nil {
		t.Fatalf("the trailer went with the upgrade: %v", err)
	}
	// Cutoff reached (max): no further jobs.
	v.e.EnsureJobs(ctx, id)
	if _, err := v.e.App.ActiveJob(ctx, id); err == nil {
		t.Fatal("no job once the cutoff is met")
	}
}

func TestAvailability(t *testing.T) {
	now := time.Date(2025, 6, 1, 0, 0, 0, 0, time.UTC)
	future := core.Entity{Kind: core.KindMovie, Extra: map[string]string{"release_date": "2025-12-01"}}
	if Available(future, nil, now) {
		t.Fatal("unreleased movie")
	}
	future.Extra["min_availability"] = "announced"
	if !Available(future, nil, now) {
		t.Fatal("announced is always available")
	}
	ep := core.Entity{Kind: core.KindTV, Extra: map[string]string{"air_date": "2025-05-01"}}
	if !Available(ep, nil, now) {
		t.Fatal("aired episode")
	}
}

type lyingProber struct{}

func (lyingProber) Probe(_ context.Context, _, claimed string) (string, string, error) {
	return `{"height":720}`, "WEBDL-720p", nil
}

func TestQualityMismatchBlocklists(t *testing.T) {
	v := setup(t)
	v.e.Probe = lyingProber{}
	ctx := context.Background()
	v.index(t, "Alien.1979.1080p.WEB-DL-LIAR")
	id, _ := v.e.Add(ctx, core.Entity{Kind: core.KindMovie, Title: "Alien", Year: 1979, Monitored: true}, false)
	v.e.SearchEntity(ctx, id, false)
	v.waitJob(t, id)
	if q := v.e.App.BestQuality(ctx, id); q != "WEBDL-720p" {
		t.Fatalf("recorded quality %q, want the real one", q)
	}
	if !v.e.App.Blocked(ctx, 1, "Alien.1979.1080p.WEB-DL-LIAR", "") {
		t.Fatal("a lying release is blocklisted")
	}
}

func TestManualImportAndOrganize(t *testing.T) {
	v := setup(t)
	ctx := context.Background()
	id, _ := v.e.Add(ctx, core.Entity{Kind: core.KindMovie, Title: "Solaris", Year: 1972, Monitored: true, IDs: map[string]string{"tmdb": "593"}}, false)
	src := filepath.Join(v.data, "manual", "solaris.mkv")
	os.MkdirAll(filepath.Dir(src), 0o755)
	os.WriteFile(src, []byte("film"), 0o644)
	dst, err := v.e.ImportFile(ctx, id, src, "DVD")
	if err != nil {
		t.Fatal(err)
	}
	if dst != filepath.Join(v.root, "Solaris (1972) {tmdb-593}", "Solaris (1972) [DVD].mkv") || !v.e.App.HasFile(ctx, id) {
		t.Fatalf("manual import to %s", dst)
	}
	if j, err := v.e.App.ActiveJob(ctx, id); err == nil {
		t.Fatalf("the wanted job should be closed: %+v", j)
	}
	// Rename the entity: organize proposes the new names, then applies them.
	ent, _ := v.e.App.Entity(ctx, id)
	ent.Title = "Solyaris"
	v.e.App.SaveEntity(ctx, ent)
	plan, err := v.e.OrganizePlan(ctx, id)
	if err != nil || len(plan) != 1 || plan[0].To != filepath.Join(v.root, "Solyaris (1972) {tmdb-593}", "Solyaris (1972) [DVD].mkv") {
		t.Fatalf("plan %+v %v", plan, err)
	}
	if n, err := v.e.Organize(ctx, id); err != nil || n != 1 {
		t.Fatalf("organize %d %v", n, err)
	}
	if _, err := os.Stat(plan[0].To); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Dir(plan[0].From)); !os.IsNotExist(err) {
		t.Fatal("the old empty folder should be removed")
	}
	files, _ := v.e.App.FilesForEntity(ctx, id)
	ent, _ = v.e.App.Entity(ctx, id)
	if len(files) != 1 || ent.Path != "Solyaris (1972) {tmdb-593}" {
		t.Fatalf("files %+v path %q", files, ent.Path)
	}
	if plan, _ := v.e.OrganizePlan(ctx, id); len(plan) != 0 {
		t.Fatalf("nothing left to organise: %+v", plan)
	}
}

// Done-when of iteration 4 (first half): a release in RAR is imported.
func TestRARReleaseIsUnpackedAndImported(t *testing.T) {
	v := setup(t)
	tmp := filepath.Join(v.data, ".tmp", "unpack")
	v.e.Unpack = &unpack.Xtractr{TmpDir: tmp}
	ctx := context.Background()
	v.client.rar["Gattaca.1997.1080p.BluRay-RARGRP"] = true
	v.index(t, "Gattaca.1997.1080p.BluRay-RARGRP")
	id, _ := v.e.Add(ctx, core.Entity{Kind: core.KindMovie, Title: "Gattaca", Year: 1997, Monitored: true}, false)
	v.e.SearchEntity(ctx, id, false)
	j := v.waitJob(t, id)
	if len(j.Imported) != 1 || filepath.Base(j.Imported[0]) != "Gattaca (1997) [Bluray-1080p].mkv" {
		t.Fatalf("imported %v", j.Imported)
	}
	if b, _ := os.ReadFile(j.Imported[0]); string(b) != "video data" {
		t.Fatalf("content %q", b)
	}
	if left, _ := os.ReadDir(tmp); len(left) != 0 {
		t.Fatalf("temporary files left: %v", left)
	}
}

func (v *env) indexTV(t *testing.T, titles ...string) {
	t.Helper()
	var items []core.Item
	for _, ti := range titles {
		p, _ := parse.TV(ti)
		items = append(items, core.Item{SourceID: 1, GUID: ti, Title: ti, Ref: core.SourceRef("magnet:?" + ti), Size: 4 << 30,
			PublishedAt: time.Now(), Parsed: p})
	}
	if _, err := v.e.Index.UpsertParsed(context.Background(), items, parse.Version); err != nil {
		t.Fatal(err)
	}
}

// Done-when of iteration 6: a full season is downloaded and imported per episode.
func TestSeasonPackImportedPerEpisode(t *testing.T) {
	v := setup(t)
	ctx := context.Background()
	v.indexTV(t, "Dark.S01.1080p.WEB-DL-PACK", "Dark.S01E01.1080p.WEB-DL-SINGLE", "Dark.S01E04.720p.HDTV-SINGLE")
	show := core.Entity{Kind: core.KindTV, Title: "Dark", Year: 2017, Monitored: true, IDs: map[string]string{"tvdb": "334824"},
		Extra: map[string]string{"series_type": "standard"}}
	for i := 1; i <= 4; i++ {
		show.Children = append(show.Children, core.Entity{Season: 1, Episode: i, Title: fmt.Sprintf("Chapter %d", i), Monitored: true,
			Extra: map[string]string{"air_date": "2017-12-01"}})
	}
	show.Children = append(show.Children, core.Entity{Season: 0, Episode: 1, Title: "Special", Monitored: false, Extra: map[string]string{}})
	id, err := v.e.Add(ctx, show, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := v.e.SearchEntity(ctx, id, false); err != nil {
		t.Fatal(err)
	}
	if len(v.client.added) != 1 || v.client.added[0] != "Dark.S01.1080p.WEB-DL-PACK" {
		t.Fatalf("one season pack should be grabbed, got %v", v.client.added)
	}
	mon := true
	eps, _ := v.e.App.Entities(ctx, store.EntityFilter{ParentID: id, Monitored: &mon})
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		v.e.Tick(ctx)
		done := 0
		for _, ep := range eps {
			// The file lands before the job is closed: wait for both.
			if _, err := v.e.App.ActiveJob(ctx, ep.ID); v.e.App.HasFile(ctx, ep.ID) && err != nil {
				done++
			}
		}
		if done == 4 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	folder := filepath.Join(filepath.Dir(v.root), "tv", "Dark (2017)", "Season 01")
	for _, name := range []string{"Dark - S01E01 - Chapter 1.mkv", "Dark - S01E02-E03.mkv", "Dark - S01E04 - Chapter 4.mkv"} {
		if _, err := os.Stat(filepath.Join(folder, name)); err != nil {
			t.Errorf("missing %s: %v", name, err)
		}
	}
	for _, ep := range eps {
		if !v.e.App.HasFile(ctx, ep.ID) || v.e.App.BestQuality(ctx, ep.ID) != "WEBDL-1080p" {
			t.Errorf("episode %d has no file", ep.Episode)
		}
		if j, err := v.e.App.ActiveJob(ctx, ep.ID); err == nil {
			t.Errorf("episode %d still has job %+v", ep.Episode, j.State)
		}
	}
	if len(v.client.added) != 1 {
		t.Fatalf("no extra grabs expected: %v", v.client.added)
	}
}

func TestNFOAndSeedingRemoval(t *testing.T) {
	v := setup(t)
	v.e.WriteNFO = func() bool { return true }
	v.e.RemoveAfterSeeding = func() bool { return true }
	ctx := context.Background()
	v.index(t, "Tron.1982.1080p.BluRay-GRP")
	id, _ := v.e.Add(ctx, core.Entity{Kind: core.KindMovie, Title: "Tron", Year: 1982, Monitored: true, IDs: map[string]string{"tmdb": "97", "imdb": "tt0084827"}}, false)
	v.e.SearchEntity(ctx, id, false)
	j := v.waitJob(t, id)
	b, err := os.ReadFile(filepath.Join(filepath.Dir(j.Imported[0]), "movie.nfo"))
	if err != nil || !strings.Contains(string(b), `<uniqueid type="tmdb" default="true">97</uniqueid>`) || !strings.Contains(string(b), "<title>Tron</title>") {
		t.Fatalf("nfo %s %v", b, err)
	}
	// Still seeding: kept. Goals met: removed from the client.
	v.e.CleanupSeeded(ctx)
	if len(v.client.removed) != 0 {
		t.Fatal("removed while seeding")
	}
	v.client.mu.Lock()
	v.client.seedDone = true
	v.client.mu.Unlock()
	v.e.CleanupSeeded(ctx)
	if len(v.client.removed) != 1 || v.client.removed[0] != "Tron.1982.1080p.BluRay-GRP" {
		t.Fatalf("removed %v", v.client.removed)
	}
	if _, err := os.Stat(j.Imported[0]); err != nil {
		t.Fatal("the library file stays after the torrent is removed")
	}
}

func TestCleanRecycle(t *testing.T) {
	v := setup(t)
	v.e.Now = func() time.Time { return time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC) }
	for _, d := range []string{"2026-11-01", "2026-12-05", "2026-12-09"} {
		os.MkdirAll(filepath.Join(v.data, ".recycle", d), 0o755)
	}
	n, err := v.e.CleanRecycle(7)
	left, _ := os.ReadDir(filepath.Join(v.data, ".recycle"))
	if err != nil || n != 1 || len(left) != 2 {
		t.Fatalf("cleaned %d, left %v, %v", n, left, err)
	}
}

// A download client that registers a new download a moment later (qBittorrent adds torrents
// asynchronously) is not taken for a lost download.
func TestNewDownloadNotYetVisible(t *testing.T) {
	v := setup(t)
	ctx := context.Background()
	v.index(t, "Arrival.2016.1080p.WEB-DL-GRP")
	id, err := v.e.Add(ctx, core.Entity{Kind: core.KindMovie, Title: "Arrival", Year: 2016, Monitored: true}, false)
	if err != nil {
		t.Fatal(err)
	}
	v.client.hidden = 2
	if err := v.e.SearchEntity(ctx, id, false); err != nil {
		t.Fatal(err)
	}
	if j := v.waitJob(t, id); j.Attempts != 0 {
		t.Fatalf("the download was failed meanwhile: %+v", j)
	}
}

// movingClient is a client nothing seeds from (direct links): the download goes once imported.
type movingClient struct{ *fakeClient }

func (movingClient) MoveOnImport() bool { return true }

// The administrator's pattern names the folder made before the download and the file after
// it; the library language picks the release; a client that does not seed loses the download.
func TestPatternLanguageAndMove(t *testing.T) {
	v := setup(t)
	ctx := context.Background()
	pattern := "{year}/{title}"
	v.e.Kinds[core.KindMovie] = movie.Handler{Naming: func(core.MediaKind) string { return pattern }}
	v.e.Language = func() string { return "es-ES" }
	mc := movingClient{v.client}
	v.e.Router = func() *download.Router { return &download.Router{Clients: []core.Downloader{mc}} }
	v.index(t, "Arrival.2016.1080p.BluRay-GRP", "Arrival.2016.720p.WEB-DL.SPANISH-GRP")
	id, err := v.e.Add(ctx, core.Entity{Kind: core.KindMovie, Title: "Arrival", Year: 2016, Monitored: true}, false)
	if err != nil {
		t.Fatal(err)
	}
	if ent, _ := v.e.App.Entity(ctx, id); ent.Path != "2016" {
		t.Fatalf("entity path %q", ent.Path)
	}
	if err := v.e.SearchEntity(ctx, id, false); err != nil {
		t.Fatal(err)
	}
	if len(v.client.added) != 1 || v.client.added[0] != "Arrival.2016.720p.WEB-DL.SPANISH-GRP" {
		t.Fatalf("grabbed %v", v.client.added)
	}
	if fi, err := os.Stat(filepath.Join(v.root, "2016")); err != nil || !fi.IsDir() {
		t.Fatalf("folder not made before the download: %v", err)
	}
	j := v.waitJob(t, id)
	want := filepath.Join(v.root, "2016", "Arrival.mkv")
	if len(j.Imported) != 1 || j.Imported[0] != want {
		t.Fatalf("imported %v", j.Imported)
	}
	if len(v.client.removed) != 1 || j.ClientRef != "" {
		t.Fatalf("download not removed after the import: %v %q", v.client.removed, j.ClientRef)
	}
}

// A folder that cannot be made stops the search before anything downloads, without
// blocklisting the releases (they are not to blame).
func TestFolderFailsBeforeDownload(t *testing.T) {
	v := setup(t)
	ctx := context.Background()
	v.index(t, "Arrival.2016.1080p.WEB-DL-GRP")
	id, err := v.e.Add(ctx, core.Entity{Kind: core.KindMovie, Title: "Arrival", Year: 2016, Monitored: true}, false)
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(v.root, "Arrival (2016)"), []byte("a file where the folder goes"), 0o644)
	if err := v.e.SearchEntity(ctx, id, false); err == nil || !strings.Contains(err.Error(), "cannot create the folder") {
		t.Fatalf("search: %v", err)
	}
	jobs, _ := v.e.App.JobsForEntity(ctx, id)
	if len(v.client.added) != 0 || jobs[0].State != core.StateWanted || !strings.Contains(jobs[0].Error, "cannot create the folder") {
		t.Fatalf("added %v, job %+v", v.client.added, jobs[0])
	}
	if v.e.App.Blocked(ctx, 1, "Arrival.2016.1080p.WEB-DL-GRP", "Arrival.2016.1080p.WEB-DL-GRP") {
		t.Fatal("the release was blocklisted")
	}
}

func (f *fakeClient) wasRemoved(ref string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Contains(f.removed, ref)
}

// A source with a minimum seeding (private tracker): its torrents stay in the client until they
// have seeded that long, after an import and after a failure too.
func TestMinimumSeedingOfTheSource(t *testing.T) {
	v := setup(t)
	ctx := context.Background()
	sid, err := v.e.App.SaveComponent(ctx, store.TableSources, store.Component{Type: "torznab", Name: "Private", Enabled: true,
		Config: map[string]string{"url": "http://tracker/api", "seed_days": "7"}})
	if err != nil || sid != 1 { // the indexed items come from source 1
		t.Fatalf("source %d %v", sid, err)
	}
	v.e.RemoveAfterSeeding = func() bool { return true }
	v.client.mu.Lock()
	v.client.seedDone, v.client.seeding = true, 2*24*time.Hour // goals of the client met, 2 days seeded
	v.client.mu.Unlock()

	v.index(t, "Heat.1995.1080p.WEB-DL-GRP")
	id, _ := v.e.Add(ctx, core.Entity{Kind: core.KindMovie, Title: "Heat", Year: 1995, Monitored: true}, false)
	v.e.SearchEntity(ctx, id, false)
	j := v.waitJob(t, id)
	if j.State != core.StateImported || j.Release.MinSeedDays != 7 {
		t.Fatalf("job %s, minimum %d", j.State, j.Release.MinSeedDays)
	}
	v.e.CleanupSeeded(ctx)
	if v.client.wasRemoved(j.ClientRef) {
		t.Fatal("removed after 2 of 7 days")
	}

	// A failed download that finished stays too, kept apart from its job.
	v.client.empty["Dune.2021.1080p.WEB-DL-BAD"] = true
	v.index(t, "Dune.2021.1080p.WEB-DL-BAD")
	dune, _ := v.e.Add(ctx, core.Entity{Kind: core.KindMovie, Title: "Dune", Year: 2021, Monitored: true}, false)
	v.e.SearchEntity(ctx, dune, false)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && !v.e.App.Blocked(ctx, 1, "Dune.2021.1080p.WEB-DL-BAD", "") {
		v.e.Tick(ctx)
		time.Sleep(20 * time.Millisecond)
	}
	if v.client.wasRemoved("Dune.2021.1080p.WEB-DL-BAD") {
		t.Fatal("a failed torrent was removed before its minimum")
	}
	if holds, _ := v.e.App.SeedHolds(ctx); len(holds) != 1 || holds[0].MinDays != 7 {
		t.Fatalf("holds %+v", holds)
	}
	v.e.CleanupSeeded(ctx)
	if v.client.wasRemoved("Dune.2021.1080p.WEB-DL-BAD") {
		t.Fatal("a kept torrent was removed before its minimum")
	}

	v.client.mu.Lock()
	v.client.seeding = 7*24*time.Hour + time.Minute
	v.client.mu.Unlock()
	v.e.RemoveAfterSeeding = nil // kept torrents go anyway: a failed job removes its download
	v.e.CleanupSeeded(ctx)
	if !v.client.wasRemoved("Dune.2021.1080p.WEB-DL-BAD") || v.client.wasRemoved(j.ClientRef) {
		t.Fatalf("removed %v", v.client.removed)
	}
	if holds, _ := v.e.App.SeedHolds(ctx); len(holds) != 0 {
		t.Fatalf("holds left %+v", holds)
	}
	v.e.RemoveAfterSeeding = func() bool { return true }
	v.e.CleanupSeeded(ctx)
	if !v.client.wasRemoved(j.ClientRef) {
		t.Fatal("the imported torrent stays after its minimum")
	}
}

// A video cut in byte pieces is joined and imported whole.
func TestByteSplitVideoIsJoined(t *testing.T) {
	v := setup(t)
	ctx := context.Background()
	v.client.pieces["Heat.1995.1080p.WEB-DL-GRP"] = true
	v.index(t, "Heat.1995.1080p.WEB-DL-GRP")
	id, _ := v.e.Add(ctx, core.Entity{Kind: core.KindMovie, Title: "Heat", Year: 1995, Monitored: true}, false)
	v.e.SearchEntity(ctx, id, false)
	j := v.waitJob(t, id)
	b, err := os.ReadFile(j.Imported[0])
	if err != nil || string(b) != "video data" || filepath.Ext(j.Imported[0]) != ".mkv" {
		t.Fatalf("imported %v %q %v", j.Imported, b, err)
	}
	if left, _ := filepath.Glob(filepath.Join(v.data, ".tmp", "join", "*")); len(left) != 0 {
		t.Fatalf("joined copy left behind: %v", left)
	}
}

// An import that fails on this machine (root folder not mounted) keeps the download, does
// not blocklist the release and is tried again later.
func TestImportRetriesWhenTheRootIsGone(t *testing.T) {
	v := setup(t)
	ctx := context.Background()
	now := time.Now()
	v.e.Now = func() time.Time { return now }
	v.index(t, "Heat.1995.1080p.WEB-DL-GRP")
	id, _ := v.e.Add(ctx, core.Entity{Kind: core.KindMovie, Title: "Heat", Year: 1995, Monitored: true}, false)
	v.e.SearchEntity(ctx, id, false)
	if err := os.Rename(v.root, v.root+".unmounted"); err != nil { // the disk goes away
		t.Fatal(err)
	}
	var j store.JobRow
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		v.e.Tick(ctx)
		j, _ = v.e.App.ActiveJob(ctx, id)
		if strings.HasPrefix(j.Error, "import failed") && !v.e.isBusy(j.ID) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if j.State != core.StateDownloaded || !strings.Contains(j.Error, "not reachable") || j.WaitUntil.IsZero() {
		t.Fatalf("job %s %q %v", j.State, j.Error, j.WaitUntil)
	}
	if v.e.App.Blocked(ctx, 1, "Heat.1995.1080p.WEB-DL-GRP", "Heat.1995.1080p.WEB-DL-GRP") || len(v.client.removed) != 0 {
		t.Fatalf("blocked or removed: %v", v.client.removed)
	}
	v.e.Tick(ctx) // before its time: nothing
	if jj, _ := v.e.App.Job(ctx, j.ID); jj.State != core.StateDownloaded {
		t.Fatalf("retried too early: %s", jj.State)
	}
	os.Rename(v.root+".unmounted", v.root)
	now = now.Add(ImportRetry + time.Minute)
	if got := v.waitJob(t, id); got.State != core.StateImported || got.Error != "" {
		t.Fatalf("after the retry %s %q", got.State, got.Error)
	}
}

// An upgrade whose new file cannot be written keeps the old file and its record.
func TestFailedUpgradeKeepsTheOldFile(t *testing.T) {
	v := setup(t)
	ctx := context.Background()
	v.index(t, "Heat.1995.720p.WEB-DL-GRP")
	id, _ := v.e.Add(ctx, core.Entity{Kind: core.KindMovie, Title: "Heat", Year: 1995, Monitored: true}, false)
	v.e.SearchEntity(ctx, id, false)
	first := v.waitJob(t, id)
	// The staging name of the new file is taken by a folder: placing it fails, the old file
	// could still be recycled.
	folder := filepath.Dir(first.Imported[0])
	os.MkdirAll(filepath.Join(folder, "Heat (1995) [Bluray-1080p].mkv.arrgo-new", "x"), 0o755)
	v.index(t, "Heat.1995.1080p.BluRay-GRP")
	items, _ := v.e.Index.Recent(ctx, 0, 1)
	v.e.RSSSync(ctx, items)
	var j store.JobRow
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		v.e.Tick(ctx)
		j, _ = v.e.App.ActiveJob(ctx, id)
		if jobs, _ := v.e.App.JobsForEntity(ctx, id); len(jobs) > 0 && jobs[0].Attempts > 0 || j.Error != "" && !v.e.isBusy(j.ID) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, err := os.Stat(first.Imported[0]); err != nil {
		t.Fatal("the old file went before the new one was in place")
	}
	if files, _ := v.e.App.FilesForEntity(ctx, id); len(files) != 1 || v.e.App.BestQuality(ctx, id) != "WEBDL-720p" {
		t.Fatalf("library files %+v", files)
	}
}

// A download its client holds on purpose (queued, retrying) is not failed as stalled.
func TestWaitingDownloadIsNotStalled(t *testing.T) {
	v := setup(t)
	ctx := context.Background()
	now := time.Now()
	v.e.Now = func() time.Time { return now }
	v.e.StalledAfter = time.Hour
	v.client.waiting = "retrying at 18:00: connection reset"
	v.index(t, "Heat.1995.1080p.WEB-DL-GRP")
	id, _ := v.e.Add(ctx, core.Entity{Kind: core.KindMovie, Title: "Heat", Year: 1995, Monitored: true}, false)
	v.e.SearchEntity(ctx, id, false)
	for i := 0; i < 5; i++ {
		now = now.Add(50 * time.Minute)
		v.e.Tick(ctx)
	}
	j, _ := v.e.App.ActiveJob(ctx, id)
	if j.State != core.StateDownloading || j.Error != v.client.waiting {
		t.Fatalf("job %s %q", j.State, j.Error)
	}
	v.client.mu.Lock()
	v.client.waiting = ""
	v.client.mu.Unlock()
	if got := v.waitJob(t, id); got.Error != "" {
		t.Fatalf("message left: %q", got.Error)
	}
}
