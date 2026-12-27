package store

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/macklus/arrgo/internal/core"
)

func movieItem(guid, raw, title string, year int) core.Item {
	return core.Item{SourceID: 1, GUID: guid, Title: raw, Ref: core.SourceRef("magnet:?" + guid),
		Parsed: core.Parsed{Kind: core.KindMovie, Title: title, Year: year, Quality: "Bluray-1080p"}}
}

func TestSubject(t *testing.T) {
	cases := []struct {
		p    core.Parsed
		want string
	}{
		{core.Parsed{Kind: core.KindMovie, Title: "The Matrix", Year: 1999, Quality: "WEBDL-720p"}, "movie|the matrix|1999||"},
		{core.Parsed{Kind: core.KindTV, Title: "Severance", Season: 2, Episode: 3}, "tv|severance|0||"},
		{core.Parsed{Kind: core.KindMusic, Title: "OK Computer", Artist: "Radiohead"}, "music|ok computer|0|radiohead|"},
		{core.Parsed{Kind: core.KindGame, Title: "Chrono Trigger", Platform: "snes"}, "game|chrono trigger|0||snes"},
		{core.Parsed{Kind: core.KindMovie}, ""},
		{core.Parsed{Title: "No kind"}, ""},
	}
	for _, c := range cases {
		if got := Subject(c.p); got != c.want {
			t.Errorf("Subject(%+v) = %q, want %q", c.p, got, c.want)
		}
	}
	// Two episodes of a series share the subject: one lookup for both.
	a := Subject(core.Parsed{Kind: core.KindTV, Title: "Severance", Season: 1, Episode: 1})
	b := Subject(core.Parsed{Kind: core.KindTV, Title: "Severance", Season: 2, Episode: 9, Quality: "WEBDL-2160p"})
	if a != b {
		t.Fatalf("episodes have different subjects: %q %q", a, b)
	}
}

func TestIdentsLifecycle(t *testing.T) {
	x := Index{openTest(t, "index")}
	ctx := context.Background()
	items := []core.Item{
		movieItem("a", "The.Matrix.1999.1080p.BluRay", "The Matrix", 1999),
		movieItem("b", "The.Matrix.1999.720p.WEB-DL", "The Matrix", 1999),
		movieItem("c", "El.Club.de.la.Lucha.1999.1080p", "El Club de la Lucha", 1999),
		movieItem("d", "Unknown.Thing.2020.1080p", "Unknown Thing", 2020),
		{SourceID: 1, GUID: "e", Title: "???", Ref: "magnet:?e"}, // nothing to identify
	}
	if _, err := x.UpsertParsed(ctx, items, 1); err != nil {
		t.Fatal(err)
	}
	pend, err := x.PendingSubjects(ctx, 10)
	if err != nil || len(pend) != 3 {
		t.Fatalf("pending = %d %v", len(pend), err)
	}
	st, _ := x.IdentStats(ctx)
	if st.Items != 4 || st.Pending != 3 || st.Identified != 0 {
		t.Fatalf("stats before = %+v", st)
	}
	now := time.Now()
	err = x.SaveIdents(ctx, []Ident{
		{Subject: "movie|the matrix|1999||", Kind: core.KindMovie, Status: IdentMatched, Key: "tmdb:603",
			IDs: map[string]string{"tmdb": "603", "imdb": "tt0133093"}, Title: "The Matrix", Year: 1999, Via: "local", At: now},
		{Subject: "movie|el club de la lucha|1999||", Kind: core.KindMovie, Status: IdentMatched, Key: "tmdb:550",
			IDs: map[string]string{"tmdb": "550"}, Title: "Fight Club", Year: 1999, Via: "local", At: now},
		{Subject: "movie|unknown thing|2020||", Kind: core.KindMovie, Status: IdentNone, Via: "local", At: now.Add(-10 * 24 * time.Hour)},
	})
	if err != nil {
		t.Fatal(err)
	}
	if pend, _ := x.PendingSubjects(ctx, 10); len(pend) != 0 {
		t.Fatalf("still pending: %+v", pend)
	}
	st, _ = x.IdentStats(ctx)
	if st.Items != 4 || st.Identified != 3 || st.Pending != 0 || st.Titles != 2 {
		t.Fatalf("stats after = %+v", st)
	}
	// The live providers get what the catalogs did not know.
	live, err := x.LivePending(ctx, 10)
	if err != nil || len(live) != 1 || live[0].GUID != "d" {
		t.Fatalf("live pending = %+v %v", live, err)
	}
	// Releases of Fight Club under its Spanish title, found by its ids.
	got, err := x.ByIdents(ctx, core.KindMovie, map[string]string{"tmdb": "550", "imdb": "tt0137523"})
	if err != nil || len(got) != 1 || got[0].GUID != "c" {
		t.Fatalf("by idents = %+v %v", got, err)
	}
	if got, _ := x.ByIdents(ctx, core.KindTV, map[string]string{"tmdb": "550"}); len(got) != 0 {
		t.Fatalf("other kind found: %+v", got)
	}
	ids, err := x.Idents(ctx, []string{got0(x, ctx, t), "-", ""})
	if err != nil || ids["movie|the matrix|1999||"].Key != "tmdb:603" || ids["movie|the matrix|1999||"].IDs["imdb"] != "tt0133093" {
		t.Fatalf("idents = %+v %v", ids, err)
	}
	// Browse filters.
	yes, _ := x.Browse(ctx, ItemFilter{Identified: "yes", Limit: 10})
	no, _ := x.Browse(ctx, ItemFilter{Identified: "no", Limit: 10})
	if len(yes) != 3 || len(no) != 2 {
		t.Fatalf("browse identified %d, not identified %d", len(yes), len(no))
	}
	// Titles not found are tried again after a while.
	if n, err := x.ExpireIdents(ctx, now.Add(-7*24*time.Hour)); err != nil || n != 1 {
		t.Fatalf("expired %d %v", n, err)
	}
	if pend, _ := x.PendingSubjects(ctx, 10); len(pend) != 1 {
		t.Fatalf("pending after expiry = %d", len(pend))
	}
}

func got0(x Index, ctx context.Context, t *testing.T) string {
	t.Helper()
	its, err := x.Browse(ctx, ItemFilter{Text: "matrix", Limit: 1})
	if err != nil || len(its) == 0 {
		t.Fatalf("browse: %v", err)
	}
	return its[0].Subject
}

func TestBackfillSubjects(t *testing.T) {
	x := Index{openTest(t, "index")}
	ctx := context.Background()
	if _, err := x.UpsertParsed(ctx, []core.Item{movieItem("a", "Heat.1995.1080p", "Heat", 1995)}, 1); err != nil {
		t.Fatal(err)
	}
	// As stored before subjects existed.
	if _, err := x.W.ExecContext(ctx, `UPDATE items SET subject = ''`); err != nil {
		t.Fatal(err)
	}
	if n, err := x.BackfillSubjects(ctx, 100); err != nil || n != 1 {
		t.Fatalf("backfilled %d %v", n, err)
	}
	if n, _ := x.BackfillSubjects(ctx, 100); n != 0 {
		t.Fatalf("backfilled again %d", n)
	}
	its, _ := x.Recent(ctx, 0, 1)
	if its[0].Subject != "movie|heat|1995||" {
		t.Fatalf("subject = %q", its[0].Subject)
	}
}

func TestPurgeKeepsIdentifiedReleases(t *testing.T) {
	x := Index{openTest(t, "index")}
	ctx := context.Background()
	_, err := x.UpsertParsed(ctx, []core.Item{
		movieItem("a", "El.Club.de.la.Lucha.1999.1080p", "El Club de la Lucha", 1999),
		movieItem("b", "Other.Film.2001.1080p", "Other Film", 2001),
	}, 1)
	if err != nil {
		t.Fatal(err)
	}
	err = x.SaveIdents(ctx, []Ident{
		{Subject: "movie|el club de la lucha|1999||", Kind: core.KindMovie, Status: IdentMatched, Key: "tmdb:550", IDs: map[string]string{"tmdb": "550"}},
		{Subject: "movie|other film|2001||", Kind: core.KindMovie, Status: IdentMatched, Key: "tmdb:1", IDs: map[string]string{"tmdb": "1"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	// The library has Fight Club (tmdb 550) under its English title.
	n, err := x.Purge(ctx, time.Now().Add(time.Hour), []string{"fight club"}, []string{"tmdb:550"})
	if err != nil || n != 1 {
		t.Fatalf("purged %d %v", n, err)
	}
	left, _ := x.Recent(ctx, 0, 10)
	if len(left) != 1 || left[0].GUID != "a" {
		t.Fatalf("left = %+v", left)
	}
	ids, _ := x.Idents(ctx, []string{"movie|other film|2001||", "movie|el club de la lucha|1999||"})
	if _, ok := ids["movie|other film|2001||"]; ok || len(ids) != 1 {
		t.Fatalf("identifications left = %+v", ids)
	}
}

// A library larger than SQLite's limit of variables per statement still purges.
func TestPurgeLargeLibrary(t *testing.T) {
	x := Index{openTest(t, "index")}
	ctx := context.Background()
	if _, err := x.UpsertParsed(ctx, []core.Item{movieItem("b", "Other.Film.2001.1080p", "Other Film", 2001)}, 1); err != nil {
		t.Fatal(err)
	}
	keep := make([]string, 40000)
	for i := range keep {
		keep[i] = fmt.Sprintf("title %d", i)
	}
	n, err := x.Purge(ctx, time.Now().Add(time.Hour), keep, keep)
	if err != nil || n != 1 {
		t.Fatalf("purged %d %v", n, err)
	}
	if _, err := x.Purge(ctx, time.Now().Add(time.Hour), nil, nil); err != nil { // temp tables dropped
		t.Fatal(err)
	}
}
