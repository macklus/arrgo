package app

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/macklus/arrgo/internal/metanode/metanodetest"
)

// waitCatalog waits until no sync of prov runs.
func waitCatalog(t *testing.T, a *App, prov string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		a.catalogs.mu.Lock()
		_, busy := a.catalogs.running[prov]
		a.catalogs.mu.Unlock()
		if !busy {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("%s still running", prov)
}

// `arrgo catalog build` packs the MusicBrainz catalog; an instance downloads and installs
// it into its open meta database; without a published catalog it indexes the dumps.
func TestPrebuiltCatalog(t *testing.T) {
	dumps := metanodetest.New(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))

	build := testConfig(t)
	build.Metanode.MusicBrainz.DumpURL = dumps.URL + "/mb"
	out := filepath.Join(t.TempDir(), "out")
	m, err := BuildPrebuilt(ctx, build, log, "musicbrainz", out, 512)
	if err != nil {
		t.Fatal(err)
	}
	all := m.Items["music"]
	if all < 2 || len(m.Parts) < 2 || m.Filters["albums_only"] != "false" {
		t.Fatalf("manifest %+v", m) // every type, also singles
	}
	if _, err := BuildPrebuilt(ctx, build, log, "imdb", out, 0); err == nil {
		t.Fatal("IMDb data may not be redistributed")
	}
	mux := http.NewServeMux()
	mux.Handle("/catalog-musicbrainz/", http.StripPrefix("/catalog-musicbrainz", http.FileServer(http.Dir(out))))
	pub := httptest.NewServer(mux)
	defer pub.Close()

	cfg := testConfig(t)
	cfg.Catalog.PrebuiltURL = pub.URL
	cfg.Metanode.MusicBrainz.DumpURL = "http://127.0.0.1:1" // the dumps are not read
	a, err := New(ctx, cfg, log, "test")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	a.ctx = ctx
	if err := a.SaveCatalog(ctx, "musicbrainz", true, map[string]string{"albums_only": "true"}); err != nil {
		t.Fatal(err)
	}
	if err := a.StartCatalogPrebuilt("musicbrainz"); err != nil {
		t.Fatal(err)
	}
	waitCatalog(t, a, "musicbrainz")
	db := a.MetaDBs["musicbrainz"]
	if c := db.Count(ctx); c["music"] != all {
		t.Fatalf("installed catalog %v (error %q)", c, a.Repo.Setting(ctx, "catalog.musicbrainz.error", ""))
	}
	if db.State(ctx, "last_sync") == "" || db.State(ctx, "dump") != dumps.MBDump {
		t.Fatal("sync state not installed: updates would start over")
	}
	if a.Repo.Setting(ctx, "catalog.musicbrainz.albums_only", "") != "false" || a.Repo.Setting(ctx, "catalog.musicbrainz.prebuilt", "") == "" {
		t.Fatal("catalog options not taken from the prebuilt catalog")
	}
	if c := a.CatalogInfo(ctx); !c.Catalogs[2].Prebuilt || !c.Catalogs[2].Indexed() || c.Catalogs[0].Prebuilt {
		t.Fatalf("catalog info %+v", c.Catalogs)
	}
	if err := a.StartCatalogPrebuilt("imdb"); err == nil {
		t.Fatal("prebuilt IMDb")
	}

	// Nothing published: the dumps are indexed instead.
	cfg2 := testConfig(t)
	cfg2.Catalog.PrebuiltURL = pub.URL + "/nothing"
	cfg2.Metanode.MusicBrainz.DumpURL = dumps.URL + "/mb"
	b, err := New(ctx, cfg2, log, "test")
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	b.ctx = ctx
	_ = b.SaveCatalog(ctx, "musicbrainz", true, map[string]string{"albums_only": "true"})
	if err := b.StartCatalogPrebuilt("musicbrainz"); err != nil {
		t.Fatal(err)
	}
	waitCatalog(t, b, "musicbrainz")
	if c := b.MetaDBs["musicbrainz"].Count(ctx); c["music"] == 0 || c["music"] >= all {
		t.Fatalf("fallback indexing %v", c) // albums and EPs only, as set
	}
}
