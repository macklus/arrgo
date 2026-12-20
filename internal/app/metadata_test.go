package app

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/macklus/arrgo/internal/catalog/metadb"
	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/kit/health"
)

// Movies and series can be looked up without a TMDB key: with a local catalog that holds
// titles, or a connected live provider. The health checks agree.
func TestMetadataWithoutTMDBKey(t *testing.T) {
	ctx := context.Background()
	cfg := testConfig(t)
	a, err := New(ctx, cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), "test")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	warns := func() string {
		var out []string
		for _, c := range a.Health.Run(ctx) {
			if strings.HasPrefix(c.Name, "Metadata for") && c.Level != health.OK {
				out = append(out, c.Name)
			}
		}
		return strings.Join(out, ",")
	}
	if a.TMDB.Configured() || a.MetadataFor(core.KindMovie) || a.MetadataFor(core.KindTV) {
		t.Fatal("nothing connected yet")
	}
	if w := warns(); !strings.Contains(w, "movie") || !strings.Contains(w, "tv") {
		t.Fatalf("health warnings %q", w)
	}
	// The IMDb catalog holds movies: movies can be looked up.
	e := core.Entity{Kind: core.KindMovie, Title: "Heat", Year: 1995, IDs: map[string]string{"imdb": "tt0113277"}}
	if err := a.MetaDBs["imdb"].Put(ctx, []metadb.Record{{Kind: core.KindMovie, ID: "tt0113277", Entity: &e}}); err != nil {
		t.Fatal(err)
	}
	if !a.MetadataFor(core.KindMovie) || a.MetadataFor(core.KindTV) {
		t.Fatal("movies from the IMDb catalog")
	}
	// TVmaze connected: series too.
	if err := a.SaveLive(ctx, "tvmaze", true, nil); err != nil {
		t.Fatal(err)
	}
	if !a.MetadataFor(core.KindTV) {
		t.Fatal("series from TVmaze")
	}
	if w := warns(); w != "" {
		t.Fatalf("health still warns: %q", w)
	}
}
