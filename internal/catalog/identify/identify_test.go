package identify

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/macklus/arrgo/internal/catalog"
	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/kit/textnorm"
	"github.com/macklus/arrgo/internal/store"
)

// fakeProv is a metadata provider over a fixed list of entities.
type fakeProv struct {
	name  string
	kinds []core.MediaKind
	ents  []core.Entity
	err   error

	mu    sync.Mutex
	calls []string
}

func (f *fakeProv) Name() string            { return f.name }
func (f *fakeProv) Kinds() []core.MediaKind { return f.kinds }

func (f *fakeProv) Lookup(_ context.Context, q core.Query) ([]core.Entity, error) {
	f.mu.Lock()
	f.calls = append(f.calls, string(q.Kind)+":"+q.Text)
	f.mu.Unlock()
	if f.err != nil {
		return nil, f.err
	}
	words := strings.Fields(textnorm.Title(q.Text))
	var out []core.Entity
	for _, e := range f.ents {
		hay := textnorm.Title(e.Title + " " + e.Extra["alt_titles"] + " " + e.Extra["artist"])
		all := e.Kind == q.Kind
		for _, w := range words {
			all = all && strings.Contains(hay, w)
		}
		if all {
			c := e
			c.Children = nil
			out = append(out, c)
		}
	}
	return out, nil
}

func (f *fakeProv) Get(_ context.Context, k core.MediaKind, id string) (*core.Entity, error) {
	for _, e := range f.ents {
		for _, v := range e.IDs {
			if e.Kind == k && v == id {
				c := e
				return &c, nil
			}
		}
	}
	return nil, core.ErrNotFound
}

func (f *fakeProv) n() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

type keyed struct {
	*fakeProv
	key string
}

func (k keyed) IDKey() string { return k.key }

func open(t *testing.T, set string) *store.DB {
	t.Helper()
	db, err := store.OpenMigrated(context.Background(), filepath.Join(t.TempDir(), set+".db"), set)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func item(guid, raw string, p core.Parsed) core.Item {
	return core.Item{SourceID: 1, GUID: guid, Title: raw, Ref: core.SourceRef("magnet:?" + guid), Parsed: p}
}

var (
	matrix = core.Entity{Kind: core.KindMovie, Title: "The Matrix", Year: 1999,
		IDs: map[string]string{"tmdb": "603", "imdb": "tt0133093"}, ImageRefs: map[string]string{"poster": "/m.jpg"}}
	fightClub = core.Entity{Kind: core.KindMovie, Title: "Fight Club", Year: 1999, IDs: map[string]string{"tmdb": "550"},
		Extra: map[string]string{"alt_titles": "El club de la lucha"}}
	severance = core.Entity{Kind: core.KindTV, Title: "Severance", Year: 2022, IDs: map[string]string{"tvmaze": "44933"}}
	okc       = core.Entity{Kind: core.KindMusic, Title: "OK Computer", Year: 1997, IDs: map[string]string{"mbid": "b1392450"},
		Extra: map[string]string{"artist": "Radiohead"}}
)

func TestIndexedReleasesIdentified(t *testing.T) {
	ctx := context.Background()
	x := store.Index{DB: open(t, "index")}
	_, err := x.UpsertParsed(ctx, []core.Item{
		item("a", "The.Matrix.1999.1080p.BluRay", core.Parsed{Kind: core.KindMovie, Title: "The Matrix", Year: 1999}),
		item("b", "The.Matrix.1999.2160p.WEB-DL", core.Parsed{Kind: core.KindMovie, Title: "The Matrix", Year: 1999}),
		item("c", "El.Club.De.La.Lucha.1999.1080p", core.Parsed{Kind: core.KindMovie, Title: "El Club De La Lucha", Year: 1999}),
		// A series released without episode markers is guessed as a movie: found as a series.
		item("d", "Severance.2022.1080p", core.Parsed{Kind: core.KindMovie, Title: "Severance", Year: 2022}),
		item("e", "Severance.S02E01.1080p", core.Parsed{Kind: core.KindTV, Title: "Severance", Season: 2, Episode: 1}),
		item("f", "Radiohead-OK_Computer-1997-FLAC", core.Parsed{Kind: core.KindMusic, Title: "OK Computer", Artist: "Radiohead", Year: 1997}),
		item("g", "The.Matrix.Resurrections.2021.1080p", core.Parsed{Kind: core.KindMovie, Title: "The Matrix Resurrections", Year: 2021}),
		item("h", "Some.Obscure.Film.2019.1080p", core.Parsed{Kind: core.KindMovie, Title: "Some Obscure Film", Year: 2019}),
	}, 1)
	if err != nil {
		t.Fatal(err)
	}
	tmdbLocal := &fakeProv{name: "meta-tmdb", kinds: []core.MediaKind{core.KindMovie, core.KindTV}, ents: []core.Entity{matrix, fightClub}}
	tvmazeLocal := &fakeProv{name: "meta-tvmaze", kinds: []core.MediaKind{core.KindTV}, ents: []core.Entity{severance}}
	mbLocal := &fakeProv{name: "meta-musicbrainz", kinds: []core.MediaKind{core.KindMusic}, ents: []core.Entity{okc}}
	live := &fakeProv{name: "tmdb", kinds: []core.MediaKind{core.KindMovie, core.KindTV}, ents: []core.Entity{
		{Kind: core.KindMovie, Title: "The Matrix Resurrections", Year: 2021, IDs: map[string]string{"tmdb": "624860"}}}}
	var got []store.Ident
	id := &Identifier{Index: x, Local: []core.MetadataProvider{tmdbLocal, keyed{tvmazeLocal, "tvmaze"}, mbLocal},
		Live: []core.MetadataProvider{live}, LivePerMinute: func() int { return 1 },
		Identified: func(_ context.Context, ids []store.Ident) { got = append(got, ids...) }}

	rep := id.Pass(ctx)
	if rep.LastErr != "" || rep.Local != 7 || rep.Live != 1 {
		t.Fatalf("report = %+v", rep)
	}
	// One lookup per title, not per release: the two Matrix releases cost one.
	n := 0
	for _, c := range tmdbLocal.calls {
		if c == "movie:The Matrix" {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("The Matrix looked up %d times: %v", n, tmdbLocal.calls)
	}
	idents := identsOf(t, x)
	want := map[string]string{
		"a": "tmdb:603", "b": "tmdb:603", "c": "tmdb:550", "d": "tvmaze:44933", "e": "tvmaze:44933",
		"f": "mbid:b1392450", "g": "tmdb:624860", "h": "",
	}
	for guid, key := range want {
		if idents[guid].Key != key {
			t.Errorf("%s identified as %q, want %q (%+v)", guid, idents[guid].Key, key, idents[guid])
		}
	}
	if k := idents["d"].Kind; k != core.KindTV {
		t.Errorf("guessed movie identified with kind %s", k)
	}
	if v := idents["g"].Via; v != ViaLive {
		t.Errorf("Resurrections via %q", v)
	}
	if v := idents["a"]; v.Via != ViaLocal || v.IDs["imdb"] != "tt0133093" || v.Poster != "/m.jpg" || v.Title != "The Matrix" {
		t.Errorf("matrix = %+v", v)
	}
	if len(got) != 6 {
		t.Errorf("identified callback heard %d titles", len(got))
	}
	// Live allowance: one a minute; "Some Obscure Film" waits for the next minute.
	if idents["h"].Live {
		t.Errorf("obscure film asked live beyond the allowance")
	}
	clock := time.Now().Add(2 * time.Minute)
	id.Now = func() time.Time { return clock }
	before := live.n()
	id.Pass(ctx)
	if live.n() != before+2 { // as a movie, then as a series
		t.Fatalf("live calls %d → %d", before, live.n())
	}
	if h := identsOf(t, x)["h"]; !h.Live || h.Status != store.IdentNone {
		t.Fatalf("obscure film after the live check = %+v", h)
	}
	// Nothing left: a pass asks nobody.
	calls := tmdbLocal.n() + live.n()
	clock = clock.Add(2 * time.Minute)
	id.Pass(ctx)
	if tmdbLocal.n()+live.n() != calls {
		t.Fatalf("idle pass made lookups")
	}
	// After RetryAfter, titles not found are tried again.
	clock = clock.Add(8 * 24 * time.Hour)
	localBefore := tmdbLocal.n()
	id.Pass(ctx)
	if tmdbLocal.n() == localBefore {
		t.Fatalf("not retried after a week")
	}
}

func identsOf(t *testing.T, x store.Index) map[string]store.Ident {
	t.Helper()
	ctx := context.Background()
	its, err := x.Recent(ctx, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	var subs []string
	for _, it := range its {
		subs = append(subs, it.Subject)
	}
	ids, err := x.Idents(ctx, subs)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]store.Ident{}
	for _, it := range its {
		out[it.GUID] = ids[it.Subject]
	}
	return out
}

func TestLiveFailureWaits(t *testing.T) {
	ctx := context.Background()
	x := store.Index{DB: open(t, "index")}
	if _, err := x.UpsertParsed(ctx, []core.Item{item("a", "Dune.2021.1080p", core.Parsed{Kind: core.KindMovie, Title: "Dune", Year: 2021})}, 1); err != nil {
		t.Fatal(err)
	}
	live := &fakeProv{name: "tmdb", kinds: []core.MediaKind{core.KindMovie, core.KindTV}, err: errors.New("429 too many requests")}
	id := &Identifier{Index: x, Local: []core.MetadataProvider{&fakeProv{name: "meta-tmdb", kinds: []core.MediaKind{core.KindMovie}}},
		Live:          []core.MetadataProvider{live, &fakeProv{name: "off", kinds: []core.MediaKind{core.KindMovie}, err: catalog.ErrNotConfigured}},
		LivePerMinute: func() int { return 10 }}
	id.Pass(ctx)
	if d := identsOf(t, x)["a"]; d.Live || d.Status != store.IdentNone {
		t.Fatalf("a failing provider marked the title as checked live: %+v", d)
	}
	// It answers again: the title is identified.
	live.err = nil
	live.ents = []core.Entity{{Kind: core.KindMovie, Title: "Dune", Year: 2021, IDs: map[string]string{"tmdb": "438631"}}}
	id.Now = func() time.Time { return time.Now().Add(time.Minute) }
	id.Pass(ctx)
	if d := identsOf(t, x)["a"]; d.Key != "tmdb:438631" {
		t.Fatalf("after the provider came back: %+v", d)
	}
}

func TestCatalogsOnlyWithoutLive(t *testing.T) {
	ctx := context.Background()
	x := store.Index{DB: open(t, "index")}
	if _, err := x.UpsertParsed(ctx, []core.Item{item("a", "Dune.2021.1080p", core.Parsed{Kind: core.KindMovie, Title: "Dune", Year: 2021})}, 1); err != nil {
		t.Fatal(err)
	}
	live := &fakeProv{name: "tmdb", kinds: []core.MediaKind{core.KindMovie}}
	id := &Identifier{Index: x, Live: []core.MetadataProvider{live}, LivePerMinute: func() int { return 0 }}
	id.Pass(ctx)
	if live.n() != 0 {
		t.Fatal("live provider asked with live_per_minute 0")
	}
	if d := identsOf(t, x)["a"]; d.Status != store.IdentNone || !d.Live {
		t.Fatalf("title not closed: %+v", d)
	}
}

func TestLibraryItemsIdentified(t *testing.T) {
	ctx := context.Background()
	app := store.App{DB: open(t, "app")}
	x := store.Index{DB: open(t, "index")}
	// Found on disk when no catalog knew them: no provider ids.
	sevID, err := app.SaveEntity(ctx, core.Entity{Kind: core.KindTV, Title: "Severance", Path: "Severance", Monitored: true})
	if err != nil {
		t.Fatal(err)
	}
	epID, _ := app.SaveEntity(ctx, core.Entity{Kind: core.KindTV, ParentID: sevID, Season: 1, Episode: 1})
	heatID, _ := app.SaveEntity(ctx, core.Entity{Kind: core.KindMovie, Title: "Heat", Year: 1995, Path: "Heat (1995)"})
	tagged, _ := app.SaveEntity(ctx, core.Entity{Kind: core.KindMovie, Title: "Alien", Year: 1979, IDs: map[string]string{"tmdb": "348"}})
	// A second folder of a film already in the library.
	dupID, _ := app.SaveEntity(ctx, core.Entity{Kind: core.KindMovie, Title: "Alien", Year: 1979, Path: "Alien copy"})

	full := severance
	full.Overview = "Office workers."
	full.Children = []core.Entity{
		{Kind: core.KindTV, Season: 1, Episode: 1, Title: "Good News About Hell", Extra: map[string]string{"air_date": "2022-02-18"}},
		{Kind: core.KindTV, Season: 1, Episode: 2, Title: "Half Loop", Extra: map[string]string{"air_date": "2022-02-18"}},
	}
	tvmaze := keyed{&fakeProv{name: "meta-tvmaze", kinds: []core.MediaKind{core.KindTV}, ents: []core.Entity{full}}, "tvmaze"}
	tmdb := &fakeProv{name: "meta-tmdb", kinds: []core.MediaKind{core.KindMovie}, ents: []core.Entity{
		{Kind: core.KindMovie, Title: "Alien", Year: 1979, IDs: map[string]string{"tmdb": "348"}}}}
	details := &catalog.Chain{Providers: []core.MetadataProvider{tmdb, tvmaze}}
	id := &Identifier{Index: x, App: app, Local: []core.MetadataProvider{tmdb, tvmaze}, Details: details}
	rep := id.Pass(ctx)
	if rep.Library != 1 {
		t.Fatalf("report = %+v", rep)
	}
	sev, _ := app.Entity(ctx, sevID)
	if sev.IDs["tvmaze"] != "44933" || sev.Overview != "Office workers." || sev.Title != "Severance" || sev.Path != "Severance" {
		t.Fatalf("series = %+v", sev)
	}
	ep, _ := app.Entity(ctx, epID)
	if ep.Title != "Good News About Hell" || ep.Extra["air_date"] != "2022-02-18" {
		t.Fatalf("episode found on disk = %+v", ep)
	}
	kids, _ := app.Entities(ctx, store.EntityFilter{ParentID: sevID})
	if len(kids) != 2 {
		t.Fatalf("episodes = %d", len(kids))
	}
	heat, _ := app.Entity(ctx, heatID)
	if len(heat.IDs) != 0 || heat.Extra[ExtraChecked] == "" {
		t.Fatalf("unknown film = %+v", heat)
	}
	dup, _ := app.Entity(ctx, dupID)
	if len(dup.IDs) != 0 || dup.Extra["ident_duplicate_of"] == "" {
		t.Fatalf("duplicate = %+v", dup)
	}
	if a, _ := app.Entity(ctx, tagged); a.IDs["tmdb"] != "348" {
		t.Fatalf("tagged film changed: %+v", a)
	}
	hist, _ := app.History(ctx, sevID, 10, 0)
	if len(hist) == 0 || hist[0].Event != "identified" {
		t.Fatalf("history = %+v", hist)
	}
	// Checked items wait for RetryAfter; the library pass runs every half hour.
	calls := tmdb.n()
	id.WakeLibrary()
	id.Pass(ctx)
	if tmdb.n() != calls {
		t.Fatalf("checked items looked up again at once")
	}
}

// careless answers any query with its titles, whatever kind was asked for.
type careless struct{ fakeProv }

func (c *careless) Lookup(context.Context, core.Query) ([]core.Entity, error) { return c.ents, nil }

// A movie is only identified as a movie (or, failing that, a series): a provider that answers
// with a book of the same title does not identify it.
func TestIdentifiesOnlyTheSameKind(t *testing.T) {
	p := &careless{fakeProv{name: "mixed", kinds: []core.MediaKind{core.KindMovie, core.KindTV, core.KindBook},
		ents: []core.Entity{{Kind: core.KindBook, Title: "Dune", Year: 2021, IDs: map[string]string{"olid": "OL1W"}}}}}
	_, prov, _, err := Lookup(context.Background(), []core.MetadataProvider{p}, core.Parsed{Kind: core.KindMovie, Title: "Dune", Year: 2021})
	if err != nil || prov != nil {
		t.Fatalf("a movie identified as a book: %v %v", prov, err)
	}
	p.ents = append(p.ents, core.Entity{Kind: core.KindMovie, Title: "Dune", Year: 2021, IDs: map[string]string{"tmdb": "438631"}})
	r, prov, k, err := Lookup(context.Background(), []core.MetadataProvider{p}, core.Parsed{Kind: core.KindMovie, Title: "Dune", Year: 2021})
	if err != nil || prov == nil || k != core.KindMovie || r.IDs["tmdb"] != "438631" {
		t.Fatalf("movie: %+v %v %s %v", r, prov, k, err)
	}
}

// A name is also tried by its alternative titles, by its sequel number written the other way
// and, in a library language other than English, by the two titles it may hold side by side
// (accepted only when both are titles of the same result).
func TestLookupTries(t *testing.T) {
	ctx := context.Background()
	prov := &fakeProv{name: "local", kinds: []core.MediaKind{core.KindMovie, core.KindTV}, ents: []core.Entity{
		{Kind: core.KindMovie, Title: "Animals", Year: 2026, IDs: map[string]string{"imdb": "tt1"}, Extra: map[string]string{"alt_titles": "Animales"}},
		{Kind: core.KindMovie, Title: "Amsterdamned 2", Year: 2025, IDs: map[string]string{"imdb": "tt2"}, Extra: map[string]string{}},
		{Kind: core.KindTV, Title: "The Office", Year: 2005, IDs: map[string]string{"imdb": "tt3"}, Extra: map[string]string{}},
		{Kind: core.KindMovie, Title: "Office", Year: 2015, IDs: map[string]string{"imdb": "tt4"}, Extra: map[string]string{}},
	}}
	provs := []core.MetadataProvider{prov}
	es := LookupOptions{Language: "es-ES", Splits: true}
	for _, c := range []struct {
		p    core.Parsed
		o    LookupOptions
		want string
	}{
		{core.Parsed{Kind: core.KindMovie, Title: "Animales", AltTitles: []string{"Animals"}, Year: 2026}, LookupOptions{}, "tt1"},
		{core.Parsed{Kind: core.KindMovie, Title: "Amsterdamned II"}, LookupOptions{}, "tt2"},
		{core.Parsed{Kind: core.KindMovie, Title: "Animales Animals", Year: 2026}, es, "tt1"},
		{core.Parsed{Kind: core.KindMovie, Title: "Animales Animals", Year: 2026}, LookupOptions{Splits: true}, ""}, // English: no splits
		{core.Parsed{Kind: core.KindMovie, Title: "Unknown Office"}, es, ""},                                        // one part only
	} {
		r, p, _, err := LookupWith(ctx, provs, c.p, c.o)
		got := ""
		if p != nil {
			got = r.IDs["imdb"]
		}
		if err != nil || got != c.want {
			t.Errorf("%+v: got %q, want %q (%v)", c.p, got, c.want, err)
		}
	}
	if textnorm.Numerals("V for Vendetta") != "" || textnorm.Numerals("Rocky II") != "Rocky 2" || textnorm.Numerals("Rocky 2") != "Rocky II" {
		t.Error("numerals")
	}
}
