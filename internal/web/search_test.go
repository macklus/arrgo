package web

import (
	"context"
	"strings"
	"testing"

	"github.com/macklus/arrgo/internal/core"
)

// The header search finds library items of every kind and links to them.
func TestGlobalSearchLibrary(t *testing.T) {
	ts, a := testServer(t)
	createUser(t, a, "admin", "admin password", "admin")
	ctx := context.Background()
	mid, _ := a.SaveEntity(ctx, core.Entity{Kind: core.KindMovie, Title: "Dune", Year: 2021, Monitored: true})
	bid, _ := a.SaveEntity(ctx, core.Entity{Kind: core.KindBook, Title: "Dune Messiah", Year: 1969, Monitored: true, Extra: map[string]string{"author": "Frank Herbert"}})
	a.SaveEntity(ctx, core.Entity{Kind: core.KindMovie, Title: "Arrival", Year: 2016})
	b := newBrowser(t, ts.URL)
	b.login("admin", "admin password")

	_, body := b.get("/ui/search?q=dune")
	for _, want := range []string{"Wanted: waiting for a release", `href="/movies/` + strconvI(mid) + `"`, `href="/books/` + strconvI(bid) + `"`, "Book · 1969 · Frank Herbert", "See all results"} {
		if !strings.Contains(body, want) {
			t.Fatalf("dropdown lacks %q: %s", want, body)
		}
	}
	if strings.Contains(body, "Arrival") {
		t.Fatal("unrelated items listed")
	}
	_, body = b.get("/ui/search?q=dune&kind=book")
	if strings.Contains(body, "/movies/"+strconvI(mid)) {
		t.Fatal("the kind tab filters")
	}
	if resp, body := b.get("/search?q=dune"); resp.StatusCode != 200 || !strings.Contains(body, "Results for") {
		t.Fatalf("results page %d", resp.StatusCode)
	}
	if _, body := b.get("/ui/search?q="); strings.TrimSpace(body) != "" {
		t.Fatal("empty query: empty dropdown")
	}
}
