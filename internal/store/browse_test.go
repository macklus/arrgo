package store

import (
	"context"
	"testing"

	"github.com/macklus/arrgo/internal/core"
)

func episodeItem(guid, raw, title string, year, season, episode int) core.Item {
	return core.Item{SourceID: 1, GUID: guid, Title: raw, Ref: core.SourceRef("magnet:?" + guid),
		Parsed: core.Parsed{Kind: core.KindTV, Title: title, Year: year, Season: season, Episode: episode, Quality: "WEBDL-1080p"}}
}

// The Available page lists a series once, whatever its releases; a series identified under
// two titles (with and without its year) is still one line. Other releases are lines of their
// own. The library filter keeps the titles of the library.
func TestBrowseGroups(t *testing.T) {
	x := Index{openTest(t, "index")}
	ctx := context.Background()
	items := []core.Item{
		episodeItem("s1", "Severance.S01E01.1080p", "Severance", 0, 1, 1),
		episodeItem("s2", "Severance.S01E02.1080p", "Severance", 0, 1, 2),
		episodeItem("s3", "Severance.2022.S02E01.2160p", "Severance", 2022, 2, 1),
		episodeItem("s4", "Severance.S01E02.720p", "Severance", 0, 1, 2),
		movieItem("m1", "The.Matrix.1999.1080p", "The Matrix", 1999),
		movieItem("m2", "The.Matrix.1999.720p", "The Matrix", 1999),
		episodeItem("u1", "Unknown.Show.S01E01", "Unknown Show", 0, 1, 1),
		episodeItem("u2", "Unknown.Show.S01E02", "Unknown Show", 0, 1, 2),
	}
	items[2].Parsed.Quality = "WEBDL-2160p"
	if _, err := x.UpsertParsed(ctx, items, 1); err != nil {
		t.Fatal(err)
	}
	sev := Ident{Kind: core.KindTV, Status: IdentMatched, Key: "tmdb:95396", Title: "Severance", Year: 2022}
	sev2022 := sev
	sev.Subject = Subject(items[0].Parsed)
	sev2022.Subject = Subject(items[2].Parsed)
	matrix := Ident{Subject: Subject(items[4].Parsed), Kind: core.KindMovie, Status: IdentMatched, Key: "tmdb:603", Title: "The Matrix", Year: 1999}
	if err := x.SaveIdents(ctx, []Ident{sev, sev2022, matrix}); err != nil {
		t.Fatal(err)
	}
	groups, err := x.BrowseGroups(ctx, ItemFilter{Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	// Unknown Show (2 releases), the two Matrix releases on their own, Severance (4 releases).
	if len(groups) != 4 {
		t.Fatalf("groups %+v", groups)
	}
	byKey := map[string]ItemGroup{}
	for _, g := range groups {
		byKey[g.Key] = g
	}
	if g := byKey["k:tmdb:95396"]; g.Count != 4 || g.Episodes != 3 || g.Latest.GUID != "s4" {
		t.Fatalf("Severance group %+v", g)
	}
	if g := byKey["s:"+Subject(items[6].Parsed)]; g.Count != 2 {
		t.Fatalf("unidentified series %+v", g)
	}
	eps, err := x.GroupItems(ctx, ItemFilter{}, "k:tmdb:95396", 100)
	if err != nil || len(eps) != 4 || eps[0].GUID != "s3" || eps[len(eps)-1].GUID != "s1" {
		t.Fatalf("episodes %+v %v", eps, err)
	}
	// Filters apply inside a group too.
	if eps, _ := x.GroupItems(ctx, ItemFilter{Quality: "WEBDL-2160p"}, "k:tmdb:95396", 100); len(eps) != 1 {
		t.Fatalf("filtered episodes %d", len(eps))
	}
	lib := []string{LibraryKey(core.KindTV, "tmdb", "95396"), LibraryKey(core.KindTV, "tmdb", "603")} // 603 is a movie
	in, _ := x.BrowseGroups(ctx, ItemFilter{InLibrary: "yes", Library: lib, Limit: 10})
	if len(in) != 1 || in[0].Key != "k:tmdb:95396" {
		t.Fatalf("in library %+v", in)
	}
	out, _ := x.BrowseGroups(ctx, ItemFilter{InLibrary: "no", Library: lib, Limit: 10})
	if len(out) != 3 {
		t.Fatalf("not in library %+v", out)
	}
	if none, _ := x.BrowseGroups(ctx, ItemFilter{InLibrary: "yes", Limit: 10}); len(none) != 0 {
		t.Fatalf("empty library %+v", none)
	}
}
