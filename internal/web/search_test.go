package web

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/kit/load"
	"github.com/macklus/arrgo/internal/library"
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

// The home page always shows this month's calendar, and the queue under it.
func TestHomeCalendarAndQueue(t *testing.T) {
	ts, a := testServer(t)
	createUser(t, a, "admin", "admin password", "admin")
	b := newBrowser(t, ts.URL)
	b.login("admin", "admin password")
	_, body := b.get("/ui/dashboard")
	for _, want := range []string{`class="cal"`, nowFunc().UTC().Format("January 2006"), `id="home-queue"`, `hx-get="/ui/queue"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("home lacks %q: %s", want, body)
		}
	}
	if strings.Contains(body, "<h2>Health</h2>") {
		t.Fatal("health is shown only with problems")
	}
	if _, body := b.get("/ui/queue"); !strings.Contains(body, "The queue is empty.") {
		t.Fatalf("queue fragment: %s", body)
	}
}

type activeScanner struct{ Scanner }

func (activeScanner) Active() []library.Activity {
	return []library.Activity{{Root: "/data/media/movies", Done: 30, Total: 120}, {Root: "/data/media/tv", Probing: true, Done: 5, Total: 10}}
}

// The home page shows what is being indexed (here a library scan and a probe pass), and that
// it is paused when the machine is busy.
func TestHomeShowsIndexing(t *testing.T) {
	a := testDB(t)
	guard := &load.Guard{Limits: load.Limits{Enabled: true, CPU: 60}, Every: time.Millisecond,
		Read: func() load.Reading { return load.Reading{PSI: true, CPU: 95, FreeMB: -1} }}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	guard.Wait(ctx) // machine busy: the work waits
	cancel()
	ts := newTS(t, New(Options{App: a, Version: "test", Log: quietLog(), Backend: &Backend{Scanner: activeScanner{}, Load: guard}}))
	createUser(t, a, "admin", "admin password", "admin")
	b := newBrowser(t, ts.URL)
	b.login("admin", "admin password")
	_, body := b.get("/ui/dashboard")
	for _, want := range []string{`id="indexing"`, "Indexing 2 library folders", "/data/media/movies", "30 of 120 new or changed files", `value="25"`,
		"5 of 10 files probed", "Paused while the machine is busy (CPU pressure 95%)", `hx-get="/ui/indexing"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("home lacks %q: %s", want, body)
		}
	}
}
