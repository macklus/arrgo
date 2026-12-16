package engine

import (
	"context"
	"testing"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/store"
)

// A release under a translated title the library item does not list is found once it has
// been identified as the item (by its provider ids).
func TestIdentifiedReleaseUnderAnotherTitle(t *testing.T) {
	v := setup(t)
	ctx := context.Background()
	v.index(t, "El.Club.De.La.Lucha.1999.1080p.BluRay.x264-GRP", "Fight.Club.2.2026.720p.WEB-DL-GRP")
	id, err := v.e.Add(ctx, core.Entity{Kind: core.KindMovie, Title: "Fight Club", Year: 1999, Monitored: true,
		IDs: map[string]string{"tmdb": "550"}}, false)
	if err != nil {
		t.Fatal(err)
	}
	res, err := v.e.Candidates(ctx, id, false)
	if err != nil {
		t.Fatal(err)
	}
	if res.Best != nil {
		t.Fatalf("found before the identification: %s", res.Best.Title)
	}
	err = v.e.Index.SaveIdents(ctx, []store.Ident{{Subject: "movie|el club de la lucha|1999||", Kind: core.KindMovie,
		Status: store.IdentMatched, Key: "tmdb:550", IDs: map[string]string{"tmdb": "550", "imdb": "tt0137523"}, Title: "Fight Club", Year: 1999}})
	if err != nil {
		t.Fatal(err)
	}
	if err := v.e.SearchEntity(ctx, id, false); err != nil {
		t.Fatal(err)
	}
	if len(v.client.added) != 1 || v.client.added[0] != "El.Club.De.La.Lucha.1999.1080p.BluRay.x264-GRP" {
		t.Fatalf("grabbed %v", v.client.added)
	}
}
