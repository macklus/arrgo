package web

import (
	"context"
	"maps"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/macklus/arrgo/internal/catalog"
	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/kit/load"
	"github.com/macklus/arrgo/internal/library"
	"github.com/macklus/arrgo/internal/media"
	"github.com/macklus/arrgo/internal/media/movie"
	"github.com/macklus/arrgo/internal/store"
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

	// The dropdown answers at once with a group per kind found; each group loads its rows.
	_, body := b.get("/ui/search?q=dune")
	for _, want := range []string{`hx-get="/ui/search/group?kind=movie&amp;q=dune"`, `hx-get="/ui/search/group?kind=book&amp;q=dune"`, "Searching…", "See all results"} {
		if !strings.Contains(body, want) {
			t.Fatalf("dropdown lacks %q: %s", want, body)
		}
	}
	if strings.Contains(body, "/ui/search/group?kind=music") {
		t.Fatal("a kind without providers nor library matches has no group")
	}
	_, body = b.get("/ui/search/group?q=dune&kind=movie")
	for _, want := range []string{"Wanted: waiting for a release", `href="/movies/` + strconvI(mid) + `"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("movie group lacks %q: %s", want, body)
		}
	}
	if strings.Contains(body, "Arrival") || strings.Contains(body, "/books/") {
		t.Fatal("unrelated items listed")
	}
	_, body = b.get("/ui/search/group?q=dune&kind=book")
	if !strings.Contains(body, `href="/books/`+strconvI(bid)+`"`) || !strings.Contains(body, "Book · 1969 · Frank Herbert") {
		t.Fatalf("book group: %s", body)
	}
	_, body = b.get("/ui/search?q=dune&kind=book")
	if strings.Contains(body, "/ui/search/group?kind=movie") || !strings.Contains(body, "kind=book&amp;q=dune&amp;only=1") {
		t.Fatalf("the kind tab filters: %s", body)
	}
	if resp, _ := b.get("/ui/search/group?q=dune&kind=nope"); resp.StatusCode != 400 {
		t.Fatalf("unknown kind: %d", resp.StatusCode)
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
	// The calendar is loaded on its own and kept by the dashboard's refreshes.
	for _, want := range []string{`id="home-calendar-box" hx-preserve="true"`, `id="home-calendar" hx-get="/ui/calendar"`, `id="home-queue"`, `hx-get="/ui/queue"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("home lacks %q: %s", want, body)
		}
	}
	if strings.Contains(body, `class="cal"`) {
		t.Fatal("the dashboard still renders the calendar at every refresh")
	}
	// The same calendar as the Calendar page, with its filters, reloaded in place.
	_, cal := b.get("/ui/calendar")
	month := nowFunc().UTC().Format("2006-01")
	for _, want := range []string{`id="home-calendar" hx-get="/ui/calendar?month=`, `class="cal"`, nowFunc().UTC().Format("January 2006"),
		"All releases", "My library", "Cinemas", "Agenda", `hx-get="/ui/calendar?month=` + month + `&amp;show=library"`,
		`href="/calendar?month=` + month + `&amp;show=library"`,
		`hx-target="#home-calendar"`, `hx-trigger="every 300s"`} {
		if !strings.Contains(cal, want) {
			t.Fatalf("home calendar lacks %q: %s", want, cal)
		}
	}
	_, cal = b.get("/ui/calendar?view=agenda&type=tv")
	if !strings.Contains(cal, "The last 7 and next 30 days") || !strings.Contains(cal, `hx-get="/ui/calendar?view=agenda&amp;show=library&amp;type=tv"`) {
		t.Fatalf("agenda with a filter: %s", cal)
	}
	// The Calendar page keeps plain links.
	if _, page := b.get("/calendar"); strings.Contains(page, `hx-target="#home-calendar"`) || !strings.Contains(page, `href="/calendar?month=`+month+`&amp;show=library"`) {
		t.Fatal("the Calendar page links reload the home calendar")
	}
	if strings.Contains(body, "<h2>Health</h2>") {
		t.Fatal("health is shown only with problems")
	}
	if _, body := b.get("/ui/queue"); !strings.Contains(body, "Nothing is downloading.") {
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
	for _, want := range []string{`id="indexing"`, "Working on 2 library folders", "/data/media/movies", "30 of 120 new or changed files", `value="25"`,
		"5 of 10 files probed", "Paused while the machine is busy (CPU pressure 95%)", `hx-get="/ui/indexing"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("home lacks %q: %s", want, body)
		}
	}
}

// The home page guides an admin until arrgo can download: folders, a source, a client (not
// needed for Telegram) and a first title. The menu hides kinds without a folder.
func TestGettingStarted(t *testing.T) {
	ts, a := testServer(t)
	ctx := context.Background()
	createUser(t, a, "admin", "admin password", "admin")
	b := newBrowser(t, ts.URL)
	b.login("admin", "admin password")
	if _, body := b.get("/ui/dashboard"); !strings.Contains(body, "Getting started") || !strings.Contains(body, "Choose folders") {
		t.Fatal("no getting started on a fresh install")
	}
	a.SaveRootFolder(ctx, store.RootFolder{Kind: core.KindMovie, Path: t.TempDir()})
	a.SaveComponent(ctx, store.TableSources, store.Component{Type: "telegram", Name: "Channel", Enabled: true, Config: map[string]string{}})
	_, body := b.get("/ui/dashboard")
	if strings.Contains(body, "Choose folders") || strings.Contains(body, "Connect qBittorrent") || !strings.Contains(body, "Add your first movie") {
		t.Fatal("done steps still asked")
	}
	a.SaveEntity(ctx, core.Entity{Kind: core.KindMovie, Title: "Heat", Year: 1995})
	if _, body := b.get("/ui/dashboard"); strings.Contains(body, "Getting started") {
		t.Fatal("getting started after everything is done")
	}
	if _, body := b.get("/"); strings.Contains(body, `href="/music"`) || !strings.Contains(body, `href="/movies"`) {
		t.Fatal("the menu shows kinds without a folder")
	}
}

// fakeMeta answers every movie lookup with the same results and records the query.
type fakeMeta struct {
	res  []core.Entity
	last core.Query
}

func (f *fakeMeta) Name() string            { return "fake" }
func (f *fakeMeta) Kinds() []core.MediaKind { return []core.MediaKind{core.KindMovie} }
func (f *fakeMeta) Get(context.Context, core.MediaKind, string) (*core.Entity, error) {
	return nil, core.ErrNotFound
}
func (f *fakeMeta) Lookup(_ context.Context, q core.Query) ([]core.Entity, error) {
	f.last = q
	out := make([]core.Entity, len(f.res))
	for i, e := range f.res {
		e.Extra = maps.Clone(e.Extra)
		out[i] = e
	}
	return out, nil
}

// The search asks in the library language and shows the translated title when there is one
// (the provider's, usually English, otherwise), puts the best matches first, takes a year at
// the end as the year, and shows the small poster.
func TestSearchLanguageAndRanking(t *testing.T) {
	a := testDB(t)
	ctx := context.Background()
	a.SetSetting(ctx, SettingLanguage, "es-ES")
	meta := &fakeMeta{res: []core.Entity{
		{Kind: core.KindMovie, Title: "The Godfather Part II", Year: 1974, IDs: map[string]string{"tmdb": "240"},
			Extra: map[string]string{"local_title": "El padrino. Parte II", "local_language": "es-ES"}},
		{Kind: core.KindMovie, Title: "The Godfather", Year: 1972, IDs: map[string]string{"tmdb": "238"},
			ImageRefs: map[string]string{"poster": "https://image.tmdb.org/t/p/w342/p.jpg"},
			Extra:     map[string]string{"local_title": "El padrino", "local_language": "es-ES"}},
		{Kind: core.KindMovie, Title: "Spirited Away", Year: 2001, IDs: map[string]string{"tmdb": "129"}, Extra: map[string]string{}},
	}}
	ts := newTS(t, New(Options{App: a, Version: "test", Log: quietLog(), Backend: &Backend{
		Meta: &catalog.Chain{Providers: []core.MetadataProvider{meta}}, Kinds: media.Registry{core.KindMovie: movie.Handler{}}}}))
	createUser(t, a, "admin", "admin password", "admin")
	b := newBrowser(t, ts.URL)
	b.login("admin", "admin password")
	_, body := b.get("/ui/search/group?q=el+padrino&kind=movie&only=1")
	if meta.last.Language != "es-ES" {
		t.Fatalf("asked in %q", meta.last.Language)
	}
	first, second := strings.Index(body, ">El padrino<"), strings.Index(body, "El padrino. Parte II")
	if first < 0 || second < 0 || first > second || !strings.Contains(body, "Spirited Away") {
		t.Fatalf("titles or order: %s", body)
	}
	if !strings.Contains(body, "https://image.tmdb.org/t/p/w92/p.jpg") || strings.Contains(body, "/w342/") {
		t.Fatalf("thumbnail size: %s", body)
	}
	b.get("/ui/search/group?q=the+godfather+1974&kind=movie")
	if meta.last.Year != 1974 || meta.last.Text != "the godfather" {
		t.Fatalf("year at the end: %+v", meta.last)
	}
}

// An add page searches as the header search does, as you type, filtered to its kind; each
// title not in the library also offers Options, its full add form.
func TestAddPageLiveSearch(t *testing.T) {
	a := testDB(t)
	meta := &fakeMeta{res: []core.Entity{{Kind: core.KindMovie, Title: "The Godfather", Year: 1972, IDs: map[string]string{"tmdb": "238"}, Extra: map[string]string{}}}}
	ts := newTS(t, New(Options{App: a, Version: "test", Log: quietLog(), Backend: &Backend{
		Meta: &catalog.Chain{Providers: []core.MetadataProvider{meta}}, Kinds: media.Registry{core.KindMovie: movie.Handler{}}}}))
	createUser(t, a, "admin", "admin password", "admin")
	b := newBrowser(t, ts.URL)
	b.login("admin", "admin password")
	if _, body := b.get("/movies/add"); !strings.Contains(body, `hx-get="/ui/search/group"`) || !strings.Contains(body, `&#34;kind&#34;:&#34;movie&#34;`) ||
		!strings.Contains(body, `id="add-live"`) {
		t.Fatalf("add page: %s", body)
	}
	_, body := b.get("/ui/search/group?q=godfather&kind=movie&only=1&add=1")
	if !strings.Contains(body, "The Godfather") || !strings.Contains(body, `href="/movies/add?key=tmdb%3A238&amp;q=godfather"`) || !strings.Contains(body, "Want it") {
		t.Fatalf("live results: %s", body)
	}
	if _, body := b.get("/ui/search/group?q=godfather&kind=movie"); strings.Contains(body, "Options…") {
		t.Fatal("Options in the header search")
	}
}

// limitScanner records the limit a scan was asked with.
type limitScanner struct {
	Scanner
	limit chan int
}

func (l limitScanner) ScanAllLimit(_ context.Context, n int) []library.Report {
	l.limit <- n
	return nil
}
func (l limitScanner) Last() map[int64]library.Report { return nil }
func (l limitScanner) Active() []library.Activity     { return nil }

// Library tools scans everything, or only the first N new items; the number is remembered.
func TestScanOnlyFirstItems(t *testing.T) {
	a := testDB(t)
	sc := limitScanner{limit: make(chan int, 1)}
	ts := newTS(t, New(Options{App: a, Version: "test", Log: quietLog(), Backend: &Backend{Scanner: sc}}))
	createUser(t, a, "admin", "admin password", "admin")
	b := newBrowser(t, ts.URL)
	b.login("admin", "admin password")
	tok := b.csrf("/library")
	b.post("/library/scan", url.Values{"_csrf": {tok}, "max_items": {"100"}})
	select {
	case n := <-sc.limit:
		if n != 100 {
			t.Fatalf("limit %d", n)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no scan")
	}
	if _, body := b.get("/library"); !strings.Contains(body, `name="max_items"`) || !strings.Contains(body, `value="100"`) {
		t.Fatalf("the limit is not remembered: %s", body)
	}
}
