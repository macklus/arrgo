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
