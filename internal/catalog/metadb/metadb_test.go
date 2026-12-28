package metadb

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/macklus/arrgo/internal/core"
)

func TestLookupTitleWithColon(t *testing.T) {
	ctx := context.Background()
	d, err := Open(ctx, filepath.Join(t.TempDir(), "meta-tmdb.db"), "tmdb", []core.MediaKind{core.KindMovie})
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	err = d.Put(ctx, []Record{{Kind: core.KindMovie, ID: "945961", Entity: &core.Entity{Kind: core.KindMovie, Title: "Alien: Romulus",
		Year: 2024, IDs: map[string]string{"tmdb": "945961", "imdb": "tt18412256"}}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"Alien: Romulus", "Alien Romulus", "tmdb:945961", "imdb:tt18412256", "tt18412256"} {
		res, err := d.Lookup(ctx, core.Query{Kind: core.KindMovie, Text: text})
		if err != nil || len(res) != 1 || res[0].IDs["tmdb"] != "945961" {
			t.Errorf("Lookup(%q) = %+v %v", text, res, err)
		}
	}
}

// A text lookup finds titles typed as you go (the last word as a prefix), puts the exact title
// before more popular titles that only contain its words, and leaves the episodes out.
func TestLookupRanksAndPrefixes(t *testing.T) {
	ctx := context.Background()
	d, err := Open(ctx, filepath.Join(t.TempDir(), "meta-imdb.db"), "imdb", []core.MediaKind{core.KindMovie, core.KindTV})
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	recs := []Record{
		{Kind: core.KindMovie, ID: "tt1", Popularity: 10, Entity: &core.Entity{Kind: core.KindMovie, Title: "Up", Year: 2009}},
		{Kind: core.KindMovie, ID: "tt2", Popularity: 90, Entity: &core.Entity{Kind: core.KindMovie, Title: "Up in the Air", Year: 2009}},
		{Kind: core.KindMovie, ID: "tt3", Popularity: 50, Entity: &core.Entity{Kind: core.KindMovie, Title: "The Godfather", Year: 1972}},
		{Kind: core.KindTV, ID: "tt4", Popularity: 5, Entity: &core.Entity{Kind: core.KindTV, Title: "Lost", Year: 2004,
			Children: []core.Entity{{Title: "Pilot", Season: 1, Episode: 1}}}},
	}
	if err := d.Put(ctx, recs); err != nil {
		t.Fatal(err)
	}
	res, _ := d.Lookup(ctx, core.Query{Kind: core.KindMovie, Text: "up"})
	if len(res) != 2 || res[0].Title != "Up" {
		t.Fatalf("exact title not first: %+v", res)
	}
	if res, _ := d.Lookup(ctx, core.Query{Kind: core.KindMovie, Text: "godfa"}); len(res) != 1 || res[0].Title != "The Godfather" {
		t.Fatalf("prefix: %+v", res)
	}
	if res, _ := d.Lookup(ctx, core.Query{Kind: core.KindTV, Text: "lost"}); len(res) != 1 || res[0].Children != nil {
		t.Fatalf("series: %+v", res)
	}
}
