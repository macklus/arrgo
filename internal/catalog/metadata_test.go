package catalog

import (
	"context"
	"testing"

	"github.com/macklus/arrgo/internal/core"
)

type fakeProv struct {
	name   string
	key    string // "" = not keyed
	got    []string
	lookup []core.Entity
}

func (f *fakeProv) Name() string            { return f.name }
func (f *fakeProv) Kinds() []core.MediaKind { return []core.MediaKind{core.KindTV} }
func (f *fakeProv) Lookup(_ context.Context, q core.Query) ([]core.Entity, error) {
	f.got = append(f.got, "lookup:"+q.Text)
	return f.lookup, nil
}
func (f *fakeProv) Get(_ context.Context, _ core.MediaKind, id string) (*core.Entity, error) {
	f.got = append(f.got, "get:"+id)
	return &core.Entity{Kind: core.KindTV, Title: f.name, IDs: map[string]string{}}, nil
}

type keyedProv struct{ *fakeProv }

func (k keyedProv) IDKey() string { return k.key }

type fakeEnricher struct{}

func (fakeEnricher) Name() string            { return "art" }
func (fakeEnricher) Kinds() []core.MediaKind { return []core.MediaKind{core.KindTV} }
func (fakeEnricher) Enrich(_ context.Context, e *core.Entity) error {
	Fill(e, map[string]string{"imdb": "tt1"}, map[string]string{"logo": "l.png"}, map[string]string{"title": "no"})
	return nil
}

// Keyed providers only get "<key>:<id>" ids (prefix stripped); bare ids never reach them,
// so a TVmaze number is not taken for a TMDB one.
func TestChainRoutesKeyedIDs(t *testing.T) {
	tmdb := &fakeProv{name: "tmdb"}
	maze := &fakeProv{name: "tvmaze", key: "tvmaze"}
	c := &Chain{Providers: []core.MetadataProvider{tmdb, keyedProv{maze}}, Enrichers: []core.Enricher{fakeEnricher{}}}
	ctx := context.Background()

	e, err := c.Get(ctx, core.KindTV, "1399")
	if err != nil || e.Title != "tmdb" || len(maze.got) != 0 {
		t.Fatalf("bare id: %v %+v maze=%v", err, e, maze.got)
	}
	e, err = c.Get(ctx, core.KindTV, "tvmaze:82")
	if err != nil || e.Title != "tvmaze" || maze.got[0] != "get:82" || len(tmdb.got) != 1 {
		t.Fatalf("keyed id: %v %+v maze=%v tmdb=%v", err, e, maze.got, tmdb.got)
	}
	if e.IDs["imdb"] != "tt1" || e.ImageRefs["logo"] != "l.png" {
		t.Fatalf("not enriched: %+v", e)
	}
	if !c.Keyed(core.KindTV, "tvmaze") || c.Keyed(core.KindTV, "tmdb") {
		t.Fatal("Keyed")
	}
	// Other prefixes are dropped and go to the unkeyed providers.
	if e, _ := c.Get(ctx, core.KindTV, "tmdb:1399"); e.Title != "tmdb" || tmdb.got[len(tmdb.got)-1] != "get:1399" {
		t.Fatalf("tmdb: prefix: %v", tmdb.got)
	}
}

// "<key>: text" searches only that provider; otherwise the first with results wins.
func TestChainLookupByPrefix(t *testing.T) {
	tmdb := &fakeProv{name: "tmdb", lookup: []core.Entity{{Title: "a"}}}
	maze := &fakeProv{name: "tvmaze", key: "tvmaze", lookup: []core.Entity{{Title: "b"}}}
	c := &Chain{Providers: []core.MetadataProvider{tmdb, keyedProv{maze}}}
	ctx := context.Background()
	if res, _ := c.Lookup(ctx, core.Query{Kind: core.KindTV, Text: "Lost"}); res[0].Title != "a" || len(maze.got) != 0 {
		t.Fatalf("default order: %+v", res)
	}
	maze.lookup[0].IDs = map[string]string{"tvmaze": "123", "imdb": "tt9"}
	res, _ := c.Lookup(ctx, core.Query{Kind: core.KindTV, Text: "TVmaze: Lost"})
	if res[0].Title != "b" || maze.got[0] != "lookup:Lost" || Key(res[0]) != "tvmaze:123" {
		t.Fatalf("prefix: %+v %v", res, maze.got)
	}
	if Key(core.Entity{IDs: map[string]string{"isbn": "1", "tmdb": "2"}}) != "tmdb:2" {
		t.Fatal("Key order")
	}
	// A colon inside a title is not a prefix.
	if _, _ = c.Lookup(ctx, core.Query{Kind: core.KindTV, Text: "Star Wars: Andor"}); tmdb.got[len(tmdb.got)-1] != "lookup:Star Wars: Andor" {
		t.Fatalf("title with colon: %v", tmdb.got)
	}
}

func TestFillKeepsExisting(t *testing.T) {
	e := core.Entity{IDs: map[string]string{"imdb": "tt9"}}
	Fill(&e, map[string]string{"imdb": "tt1", "tvdb": "5"}, map[string]string{"poster": "p"}, nil)
	if e.IDs["imdb"] != "tt9" || e.IDs["tvdb"] != "5" || e.ImageRefs["poster"] != "p" {
		t.Fatalf("%+v", e)
	}
}

func TestGateOff(t *testing.T) {
	on := false
	g := Gate{MetadataProvider: keyedProv{&fakeProv{name: "x", key: "x"}}, On: func() bool { return on }}
	if _, err := g.Lookup(context.Background(), core.Query{}); err != ErrNotConfigured {
		t.Fatal(err)
	}
	if g.IDKey() != "x" {
		t.Fatal("IDKey")
	}
	on = true
	if _, err := g.Get(context.Background(), core.KindTV, "1"); err != nil {
		t.Fatal(err)
	}
}

// A search only returns titles of the kind asked for, whatever a provider answers.
func TestLookupKeepsTheKind(t *testing.T) {
	p := &fakeProv{name: "mixed", lookup: []core.Entity{
		{Kind: core.KindBook, Title: "Dark (novel)"},
		{Kind: core.KindTV, Title: "Dark"},
		{Title: "Kind not said"},
	}}
	res, err := (&Chain{Providers: []core.MetadataProvider{p}}).Lookup(context.Background(), core.Query{Kind: core.KindTV, Text: "dark"})
	if err != nil || len(res) != 2 || res[0].Title != "Dark" || res[1].Title != "Kind not said" {
		t.Fatalf("%+v %v", res, err)
	}
}
