package app

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/macklus/arrgo/internal/catalog/metanode/metanodetest"
	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/kit/config"
	"github.com/macklus/arrgo/internal/kit/ghrelease"
	"github.com/macklus/arrgo/internal/kit/ghrelease/ghreleasetest"
)

// The daily worker keeps IMDb in the private repository: it starts from the full backup the
// instance uploaded, syncs the provider and publishes the changes. The instance stores only
// those changes (it never asks the provider), a new installation imports the full backup and
// then the changes, and once the full backup is a week old the worker publishes a new one
// that the instance follows without downloading it.
func TestCatalogWorker(t *testing.T) {
	dumps := metanodetest.New(t)
	gh := ghreleasetest.New(t)
	old := catalogPushRetryWait
	catalogPushRetryWait = 10 * time.Millisecond
	defer func() { catalogPushRetryWait = old }()
	oldWait := ghrelease.RetryWait
	ghrelease.RetryWait = time.Millisecond
	defer func() { ghrelease.RetryWait = oldWait }()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	conf := func() config.Config {
		c := testConfig(t)
		c.Metanode.IMDb.DatasetURL, c.Metanode.IMDb.WikidataURL = dumps.URL+"/imdb", dumps.URL+"/sparql"
		return c
	}
	asked := func() int {
		dumps.Mu.Lock()
		defer dumps.Mu.Unlock()
		return dumps.Calls["/imdb/title.ratings.tsv.gz"]
	}

	a, err := New(ctx, conf(), log, "test")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	a.ctx, a.githubAPI = ctx, gh.URL
	// Indexed before the repository is connected: with it connected arrgo indexes nothing.
	_ = a.SaveCatalog(ctx, "imdb", true, nil)
	if err := a.StartCatalog("imdb"); err != nil {
		t.Fatal(err)
	}
	waitCatalog(t, a, "imdb")
	if err := a.ConnectGitHub(ctx, "me/catalogs", gh.Token); err != nil {
		t.Fatal(err)
	}
	uploadNow(t, a, "imdb")
	if len(gh.Published(githubTagPrefix+"imdb-")) != 1 {
		t.Fatalf("no full backup uploaded: %s", a.Repo.Setting(ctx, catalogKey("imdb", "github_result"), ""))
	}

	if err := a.SetGitHubNightly(ctx, "4:30"); err != nil || a.Repo.Setting(ctx, SettingGitHubNightly, "") != "04:30" {
		t.Fatalf("nightly time: %v %q", err, a.Repo.Setting(ctx, SettingGitHubNightly, ""))
	}
	if err := a.SetGitHubNightly(ctx, "25:00"); err == nil {
		t.Fatal("a wrong time saved")
	}

	// IMDb adds a movie; the worker publishes the change.
	dumps.Mu.Lock()
	dumps.IMDbStamp = "Wed, 02 Dec 2026 00:00:00 GMT"
	dumps.IMDbRatings = append(dumps.IMDbRatings, "tt0234215\t7.2\t600000")
	dumps.IMDbBasics = append(dumps.IMDbBasics, "tt0234215\tmovie\tThe Matrix Reloaded\tThe Matrix Reloaded\t0\t2003\t\\N\t138\tAction,Sci-Fi")
	dumps.Mu.Unlock()
	worker := WorkerOptions{Provider: "imdb", Work: t.TempDir(), Repo: "me/catalogs", Token: gh.Token, API: gh.URL,
		MinVotes: -1, MinPopularity: -1, Now: func() time.Time { return time.Now().Add(time.Hour) }}
	if err := RunCatalogWorker(ctx, conf(), log, worker); err != nil {
		t.Fatal(err)
	}
	g := a.GitHubCatalogs(ctx)
	if len(g.Deltas) != 1 || g.Deltas[0].Count < 1 || g.Deltas[0].Error != "" {
		t.Fatalf("published changes: %+v", g.Deltas)
	}

	// The instance stores the change without asking IMDb.
	before := asked()
	if _, err := a.UpdateFromGitHub(ctx); err != nil {
		t.Fatal(err)
	}
	waitCatalog(t, a, "imdb")
	db := a.MetaDBs["imdb"]
	if e, err := db.Get(ctx, core.KindMovie, "tt0234215"); err != nil || e == nil || e.Title != "The Matrix Reloaded" {
		t.Fatalf("change not stored: %v %v (%s)", e, err, a.Repo.Setting(ctx, catalogKey("imdb", "github_result"), ""))
	}
	if asked() != before {
		t.Fatal("the instance asked IMDb")
	}
	// With the repository connected the schedule never updates it from the provider, however
	// old it is.
	_ = db.SetState(ctx, "last_sync", strconv.FormatInt(time.Now().Add(-30*24*time.Hour).Unix(), 10))
	a.updateCatalogs(ctx)
	if a.catalogRunning("imdb") {
		t.Fatal("the schedule updated a catalog the worker keeps")
	}
	// Run again with nothing new: nothing to store.
	_ = db.SetState(ctx, "last_sync", a.Repo.Setting(ctx, catalogKey("imdb", "delta_to"), ""))
	if _, err := a.UpdateFromGitHub(ctx); err != nil {
		t.Fatal(err)
	}
	waitCatalog(t, a, "imdb")

	// A new installation imports the full backup and then the changes.
	b, err := New(ctx, conf(), log, "test")
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	b.ctx, b.githubAPI = ctx, gh.URL
	if err := b.ConnectGitHub(ctx, "me/catalogs", gh.Token); err != nil {
		t.Fatal(err)
	}
	_ = b.SaveCatalog(ctx, "imdb", true, nil)
	before = asked()
	if _, err := b.UpdateFromGitHub(ctx); err != nil {
		t.Fatal(err)
	}
	waitCatalog(t, b, "imdb")
	if e, _ := b.MetaDBs["imdb"].Get(ctx, core.KindMovie, "tt0234215"); e == nil {
		t.Fatalf("new installation without the change (%s)", b.Repo.Setting(ctx, catalogKey("imdb", "github_result"), ""))
	}
	if e, _ := b.MetaDBs["imdb"].Get(ctx, core.KindMovie, "tt0133093"); e == nil || asked() != before {
		t.Fatal("new installation without the full backup, or it asked IMDb")
	}

	// A week later the worker publishes a new full backup; the instance follows the changes
	// from it without downloading it.
	fullTag := gh.Published(githubTagPrefix + "imdb-")[0].Tag
	dumps.Mu.Lock()
	dumps.IMDbStamp = "Thu, 10 Dec 2026 00:00:00 GMT"
	dumps.IMDbRatings = append(dumps.IMDbRatings, "tt0242653\t6.7\t500000")
	dumps.IMDbBasics = append(dumps.IMDbBasics, "tt0242653\tmovie\tThe Matrix Revolutions\tThe Matrix Revolutions\t0\t2003\t\\N\t129\tAction,Sci-Fi")
	dumps.Mu.Unlock()
	worker.Now = func() time.Time { return time.Now().Add(8 * 24 * time.Hour) }
	// GitHub fails once on its side on each deletion: sent again.
	failed := map[string]bool{}
	gh.FailCall = func(method, path string) int {
		if method == http.MethodDelete && !failed[path] {
			failed[path] = true
			return http.StatusInternalServerError
		}
		return 0
	}
	if err := RunCatalogWorker(ctx, conf(), log, worker); err != nil {
		t.Fatal(err)
	}
	gh.FailCall = nil
	pub := gh.Published(githubTagPrefix + "imdb-")
	if len(pub) != 1 || pub[0].Tag == fullTag || gh.Drafts() != 0 {
		t.Fatalf("new full backup: %d published, drafts %d", len(pub), gh.Drafts())
	}
	gh.Mu.Lock()
	downloads := gh.Downloads
	gh.Mu.Unlock()
	if _, err := a.UpdateFromGitHub(ctx); err != nil {
		t.Fatal(err)
	}
	waitCatalog(t, a, "imdb")
	if e, _ := db.Get(ctx, core.KindMovie, "tt0242653"); e == nil {
		t.Fatalf("change after the new full backup not stored (%s)", a.Repo.Setting(ctx, catalogKey("imdb", "github_result"), ""))
	}
	gh.Mu.Lock()
	got := gh.Downloads - downloads
	gh.Mu.Unlock()
	if got > 2 { // delta.json and the changes, not the full backup's parts
		t.Fatalf("the instance downloaded %d files", got)
	}

	// A catalog without a full backup in the repository has nothing to start from.
	err = RunCatalogWorker(ctx, conf(), log, WorkerOptions{Provider: "tmdb", TMDBKey: "key", Work: t.TempDir(),
		Repo: "me/catalogs", Token: gh.Token, API: gh.URL, MinVotes: -1, MinPopularity: -1})
	if !errors.Is(err, ErrNoFullBackup) {
		t.Fatalf("tmdb without a full backup: %v", err)
	}
}

// A catalog missing from the repository is built from scratch by the worker and published as
// its first full backup; while that backup is younger than FullEvery the worker does nothing,
// then it publishes a new one. An instance with the repository connected downloads it and
// never asks the provider.
func TestCatalogWorkerBuildsMissing(t *testing.T) {
	dumps := metanodetest.New(t)
	gh := ghreleasetest.New(t)
	old := catalogPushRetryWait
	catalogPushRetryWait = 10 * time.Millisecond
	defer func() { catalogPushRetryWait = old }()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	conf := func() config.Config {
		c := testConfig(t)
		c.Metanode.MusicBrainz.DumpURL = dumps.URL + "/mb"
		return c
	}
	dumpPath := "/mb/" + dumps.MBDump + "/release-group.tar.xz"
	downloads := func() int {
		dumps.Mu.Lock()
		defer dumps.Mu.Unlock()
		return dumps.Calls[dumpPath]
	}
	prefix := githubTagPrefix + "musicbrainz-"
	worker := WorkerOptions{Provider: "musicbrainz", Work: t.TempDir(), Repo: "me/catalogs", Token: gh.Token, API: gh.URL,
		MinVotes: -1, MinPopularity: -1}

	// Not in the repository: built and published, with the prebuilt catalog's options.
	if err := RunCatalogWorker(ctx, conf(), log, worker); err != nil {
		t.Fatal(err)
	}
	pub := gh.Published(prefix)
	if len(pub) != 1 || downloads() != 1 || gh.Drafts() != 0 {
		t.Fatalf("first build: %d releases, dump downloaded %d times", len(pub), downloads())
	}
	first := pub[0].Tag

	// Recent enough: nothing to do.
	if err := RunCatalogWorker(ctx, conf(), log, worker); err != nil {
		t.Fatal(err)
	}
	if pub := gh.Published(prefix); len(pub) != 1 || pub[0].Tag != first || downloads() != 1 {
		t.Fatalf("second run within a week: %d releases, dump downloaded %d times", len(pub), downloads())
	}

	// An instance with the repository connected downloads it and never asks the provider.
	a, err := New(ctx, conf(), log, "test")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	a.ctx, a.githubAPI = ctx, gh.URL
	if err := a.ConnectGitHub(ctx, "me/catalogs", gh.Token); err != nil {
		t.Fatal(err)
	}
	_ = a.SaveCatalog(ctx, "musicbrainz", true, nil)
	if err := a.StartCatalog("musicbrainz"); err != nil {
		t.Fatal(err)
	}
	waitCatalog(t, a, "musicbrainz")
	if n := a.MetaDBs["musicbrainz"].Count(ctx)["music"]; n == 0 || downloads() != 1 {
		t.Fatalf("instance: %d titles, dump downloaded %d times (%s)", n, downloads(),
			a.Repo.Setting(ctx, catalogKey("musicbrainz", "github_result"), ""))
	}

	// A week later: synced and published again, the older backup deleted.
	worker.Now = func() time.Time { return time.Now().Add(8 * 24 * time.Hour) }
	if err := RunCatalogWorker(ctx, conf(), log, worker); err != nil {
		t.Fatal(err)
	}
	if pub := gh.Published(prefix); len(pub) != 1 || pub[0].Tag == first {
		t.Fatalf("weekly refresh: %d releases", len(pub))
	}
}
