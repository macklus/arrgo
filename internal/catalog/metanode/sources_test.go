package metanode

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/macklus/arrgo/internal/catalog/metadb"
	"github.com/macklus/arrgo/internal/catalog/metanode/metanodetest"
	"github.com/macklus/arrgo/internal/catalog/providers/openlibrary"
	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/kit/pack"
)

func openDB(t *testing.T, prov string, kinds ...core.MediaKind) *metadb.DB {
	db, err := metadb.Open(context.Background(), filepath.Join(t.TempDir(), "meta-"+prov+".db"), prov, kinds)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func quiet() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func TestMusicBrainzDumps(t *testing.T) {
	ctx := context.Background()
	f := metanodetest.New(t)
	db := openDB(t, "musicbrainz", core.KindMusic)
	src := &MusicBrainzSource{DumpURL: f.URL + "/mb", Types: []string{"Album", "EP"}, Log: quiet()}
	t0 := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	if err := src.Sync(ctx, db, t0); err != nil {
		t.Fatal(err)
	}
	if c := db.Count(ctx); c[core.KindMusic] != 2 {
		t.Fatalf("albums %v (the single is skipped)", c)
	}
	res, err := db.Lookup(ctx, core.Query{Kind: core.KindMusic, Text: "Radiohead - OK Computer"})
	if err != nil || len(res) == 0 || res[0].IDs["mbid"] != "rg-okc" || res[0].Year != 1997 || res[0].Extra["artist"] != "Radiohead" {
		t.Fatalf("artist - album lookup: %+v %v", res, err)
	}
	// Same dump: nothing is downloaded again.
	if err := src.Sync(ctx, db, t0.Add(time.Hour)); err != nil || f.Calls["/mb/"+f.MBDump+"/release-group.tar.xz"] != 1 {
		t.Fatalf("re-download: %v %v", err, f.Calls)
	}
	// A new dump: Kid A is gone and OK Computer changed. The delta carries both.
	f.Mu.Lock()
	f.MBDump = "20261205-001001"
	f.MBLines = []string{`{"id":"rg-okc","title":"OK Computer OKNOTOK","first-release-date":"1997-05-21","primary-type":"Album","artist-credit":[{"name":"Radiohead","artist":{"id":"a-rh","name":"Radiohead"}}]}`}
	f.Mu.Unlock()
	t1 := t0.Add(96 * time.Hour)
	if err := src.Sync(ctx, db, t1); err != nil {
		t.Fatal(err)
	}
	recs, _ := db.Since(ctx, t0)
	if len(recs) != 2 || recs[0].Entity.Title != "OK Computer OKNOTOK" || !recs[1].Deleted || recs[1].ID != "rg-kida" {
		t.Fatalf("delta %+v", recs)
	}
}

func TestOpenLibraryDumps(t *testing.T) {
	ctx := context.Background()
	f := metanodetest.New(t)
	db := openDB(t, "openlibrary", core.KindBook)
	src := &OpenLibrarySource{DumpURL: f.URL + "/ol", APIURL: f.URL + "/ol", RequireCover: true,
		API: openlibrary.New(f.URL+"/ol", nil), Log: quiet()}
	t0 := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	if err := src.Sync(ctx, db, t0); err != nil {
		t.Fatal(err)
	}
	e, err := db.Get(ctx, core.KindBook, "OL1W")
	if err != nil || e.Title != "Dune" || e.Extra["author"] != "Frank Herbert" || e.Year != 1965 {
		t.Fatalf("work %+v %v", e, err)
	}
	if c := db.Count(ctx); c[core.KindBook] != 1 {
		t.Fatalf("works %v (no stubs or redirects)", c)
	}
	if res, _ := db.Lookup(ctx, core.Query{Kind: core.KindBook, Text: "Frank Herbert - Dune"}); len(res) != 1 {
		t.Fatalf("author - title lookup: %+v", res)
	}
	if db.Scratch(ctx, "/authors/OL1A") != "" {
		t.Fatal("scratch space must be emptied")
	}
	// Next days: same dump, the recent changes are read and carried works refreshed.
	f.Mu.Lock()
	f.OLChanges = `[{"kind":"edit-book","changes":[{"key":"/works/OL1W","revision":4},{"key":"/works/OL999W","revision":1}]}]`
	f.OLWorkAPI = `{"key":"/works/OL1W","title":"Dune (Revised)","covers":[123],"authors":[{"author":{"key":"/authors/OL1A"}}]}`
	f.Mu.Unlock()
	if err := src.Sync(ctx, db, t0.Add(48*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if f.Calls["/ol/recentchanges/2026/12/01.json"] != 1 || f.Calls["/ol/recentchanges/2026/12/02.json"] != 1 || f.Calls["/ol/"+f.OLDump] != 3 {
		t.Fatalf("calls %v", f.Calls)
	}
	if e, _ := db.Get(ctx, core.KindBook, "OL1W"); e.Title != "Dune (Revised)" || e.IDs["isbn"] != "9780441013593" {
		t.Fatalf("change not applied: %+v", e)
	}
	if _, err := db.Get(ctx, core.KindBook, "OL999W"); err == nil {
		t.Fatal("works not carried are not added from changes")
	}
}

func TestIMDbDatasetsWithWikidata(t *testing.T) {
	ctx := context.Background()
	f := metanodetest.New(t)
	db := openDB(t, "imdb", core.KindMovie, core.KindTV)
	src := &IMDbSource{DatasetURL: f.URL + "/imdb", WikidataURL: f.URL + "/sparql", MinVotes: 1000, Log: quiet()}
	if err := src.Sync(ctx, db, time.Now()); err != nil {
		t.Fatal(err)
	}
	c := db.Count(ctx)
	if c[core.KindMovie] != 1 || c[core.KindTV] != 1 {
		t.Fatalf("counts %v (few votes and adult titles are skipped)", c)
	}
	m, err := db.Get(ctx, core.KindMovie, "tt0133093")
	if err != nil || m.Title != "The Matrix" || m.Year != 1999 || m.IDs["tmdb"] != "603" || m.Extra["runtime"] != "136" {
		t.Fatalf("movie %+v %v", m, err)
	}
	// TMDB ids resolve through the cross ids.
	if e, err := db.Get(ctx, core.KindTV, "1396"); err != nil || e.Title != "Breaking Bad" || len(e.Children) != 2 ||
		e.Children[1].Title != "Cat's in the Bag..." || e.Children[1].Season != 1 || e.Children[1].Episode != 2 || e.Extra["status"] != "Ended" {
		t.Fatalf("series %+v %v", e, err)
	}
	if res, _ := db.Lookup(ctx, core.Query{Kind: core.KindMovie, Text: "tmdb:603"}); len(res) != 1 || res[0].IDs["imdb"] != "tt0133093" {
		t.Fatalf("tmdb: lookup %+v", res)
	}
	if res, _ := db.Lookup(ctx, core.Query{Kind: core.KindMovie, Text: "matrix", Year: 1999}); len(res) != 1 {
		t.Fatalf("title lookup %+v", res)
	}
	// Unchanged datasets are not imported again.
	before := f.Calls["/imdb/title.basics.tsv.gz"]
	src.Sync(ctx, db, time.Now())
	if f.Calls["/imdb/title.basics.tsv.gz"] != before {
		t.Fatal("unchanged datasets re-imported")
	}
}

// One node maintains several providers; a friend syncs all of them from one feed URL.
func TestNodeDirectoryServesEveryProvider(t *testing.T) {
	ctx := context.Background()
	f := metanodetest.New(t)
	key, _ := pack.LoadOrCreateKey(filepath.Join(t.TempDir(), "k"))
	dir := t.TempDir()
	mk := func(src Source, kinds ...core.MediaKind) *Node {
		return &Node{Source: src, DB: openDB(t, src.Provider(), kinds...), Key: key, Publisher: func() string { return "bob" },
			Dir: filepath.Join(dir, src.Provider()), Log: quiet()}
	}
	nodes := []*Node{
		mk(&MusicBrainzSource{DumpURL: f.URL + "/mb"}, core.KindMusic),
		mk(&OpenLibrarySource{DumpURL: f.URL + "/ol", RequireCover: true}, core.KindBook),
		mk(&IMDbSource{DatasetURL: f.URL + "/imdb", WikidataURL: "off", MinVotes: 1000}, core.KindMovie, core.KindTV),
	}
	for _, n := range nodes {
		if err := n.Sync(ctx); err != nil {
			t.Fatal(err)
		}
		if _, err := n.Publish(ctx); err != nil {
			t.Fatal(err)
		}
	}
	srv := httptest.NewServer(http.StripPrefix("/packs/meta", Directory(nodes)))
	defer srv.Close()
	dbs := map[string]*metadb.DB{
		"musicbrainz": openDB(t, "musicbrainz", core.KindMusic),
		"openlibrary": openDB(t, "openlibrary", core.KindBook),
		"imdb":        openDB(t, "imdb", core.KindMovie, core.KindTV),
	}
	sub := &Subscriber{DBs: dbs, App: appStore(t), Feeds: func() []string { return []string{srv.URL + "/packs/meta/"} }}
	n, err := sub.Sync(ctx)
	if err != nil || n != 3+1+2 {
		t.Fatalf("synced %d %v", n, err)
	}
	if _, err := dbs["openlibrary"].Get(ctx, core.KindBook, "OL1W"); err != nil {
		t.Fatal(err)
	}
	if res, _ := dbs["imdb"].Lookup(ctx, core.Query{Kind: core.KindMovie, Text: "imdb:tt0133093"}); len(res) != 1 {
		t.Fatal("imdb pack not applied")
	}
}

// MinVotes 0 keeps the whole catalog: titles with few votes and without any rating.
func TestIMDbWholeCatalog(t *testing.T) {
	ctx := context.Background()
	f := metanodetest.New(t)
	f.Mu.Lock()
	f.IMDbBasics = append(f.IMDbBasics, "tt0000002\tmovie\tUnrated Film\tUnrated Film\t0\t1985\t\\N\t80\tDrama",
		"tt0000003\ttvMiniSeries\tUnrated Series\tUnrated Series\t0\t2001\t2001\t45\tDrama",
		"tt0000004\ttvEpisode\tPart Two\tPart Two\t0\t2001\t\\N\t45\tDrama",
		"tt0000005\tshort\tA Short\tA Short\t0\t1999\t\\N\t5\tShort")
	f.IMDbEpisode = append(f.IMDbEpisode, "tt0000004\ttt0000003\t1\t2")
	f.Mu.Unlock()
	db := openDB(t, "imdb", core.KindMovie, core.KindTV)
	src := &IMDbSource{DatasetURL: f.URL + "/imdb", WikidataURL: "off", MinVotes: 0, Log: quiet()}
	if err := src.Sync(ctx, db, time.Now()); err != nil {
		t.Fatal(err)
	}
	// The Matrix, Obscure (10 votes), Unrated Film; Breaking Bad, Unrated Series. Adult
	// titles and shorts are left out.
	if c := db.Count(ctx); c[core.KindMovie] != 3 || c[core.KindTV] != 2 {
		t.Fatalf("counts %v", c)
	}
	s, err := db.Get(ctx, core.KindTV, "tt0000003")
	if err != nil || len(s.Children) != 1 || s.Children[0].Title != "Part Two" || s.Children[0].Episode != 2 || s.Children[0].Year != 2001 {
		t.Fatalf("unrated series %+v %v", s, err)
	}
	if bb, _ := db.Get(ctx, core.KindTV, "tt0903747"); bb == nil || len(bb.Children) != 2 || bb.Children[0].Title != "Pilot" {
		t.Fatalf("episodes in order: %+v", bb)
	}
	if _, err := os.Stat(db.Path + ".scratch"); !os.IsNotExist(err) {
		t.Fatalf("the scratch file is left behind: %v", err)
	}
}

// Once a dump is read, the sync says what it still does: saving the last titles, then removing
// those the provider no longer has.
func TestSyncReportsFinishingSteps(t *testing.T) {
	f := metanodetest.New(t)
	db := openDB(t, "musicbrainz", core.KindMusic)
	var mu sync.Mutex
	var steps []string
	ctx := WithProgress(context.Background(), func(p Progress) {
		mu.Lock()
		defer mu.Unlock()
		if p.Step != "" && (len(steps) == 0 || steps[len(steps)-1] != p.Step) {
			steps = append(steps, p.Step)
		}
	})
	src := &MusicBrainzSource{DumpURL: f.URL + "/mb", Log: quiet()}
	if err := src.Sync(ctx, db, time.Now()); err != nil {
		t.Fatal(err)
	}
	if len(steps) != 2 || steps[0] != StepSaving || steps[1] != StepSweeping {
		t.Fatalf("steps %v", steps)
	}
}

// With a library language, the IMDb catalog adds each title's names in it (title.akas, by
// language or by a country of it, the language's own country first): releases named in it
// are found, and shown in it. A mirror without the file still imports the rest.
func TestIMDbTitlesInLanguage(t *testing.T) {
	ctx := context.Background()
	f := metanodetest.New(t)
	f.Mu.Lock()
	f.IMDbAkas = []string{"titleId\tordering\ttitle\tregion\tlanguage\ttypes\tattributes\tisOriginalTitle",
		"tt0133093\t1\tThe Matrix\tUS\t\\N\t\\N\t\\N\t0",
		"tt0133093\t2\tMatrix\tAR\t\\N\t\\N\t\\N\t0",
		"tt0133093\t3\tLa matriz\tES\t\\N\t\\N\t\\N\t0",
		"tt0133093\t4\tMatrix (fr)\tFR\t\\N\t\\N\t\\N\t0",
		"tt0903747\t1\tBreaking Bad: Rompiendo el mal\t\\N\tes\t\\N\t\\N\t0"}
	f.Mu.Unlock()
	db := openDB(t, "imdb", core.KindMovie, core.KindTV)
	src := &IMDbSource{DatasetURL: f.URL + "/imdb", WikidataURL: "off", MinVotes: 1000, Language: "es-ES", Log: quiet()}
	if err := src.Sync(ctx, db, time.Now()); err != nil {
		t.Fatal(err)
	}
	m, err := db.Get(ctx, core.KindMovie, "tt0133093")
	if err != nil || m.Extra["local_title"] != "La matriz" || m.Extra["local_language"] != "es-ES" ||
		!strings.Contains(m.Extra["alt_titles"], "Matrix") || strings.Contains(m.Extra["alt_titles"], "(fr)") {
		t.Fatalf("movie %+v %v", m, err)
	}
	if res, _ := db.Lookup(ctx, core.Query{Kind: core.KindMovie, Text: "la matriz"}); len(res) != 1 {
		t.Fatalf("found by its Spanish title: %+v", res)
	}
	if res, _ := db.Lookup(ctx, core.Query{Kind: core.KindTV, Text: "rompiendo el mal"}); len(res) != 1 {
		t.Fatalf("found by its title marked Spanish: %+v", res)
	}
	// Without the file: imported all the same, the titles in the language tried next time.
	f.Mu.Lock()
	f.IMDbAkas, f.IMDbStamp = nil, "Mon, 02 Jan 2027 00:00:00 GMT"
	f.Mu.Unlock()
	db2 := openDB(t, "imdb", core.KindMovie, core.KindTV)
	if err := src.Sync(ctx, db2, time.Now()); err != nil || db2.Count(ctx)[core.KindMovie] != 1 {
		t.Fatalf("without akas: %v %v", err, db2.Count(ctx))
	}
	if strings.Contains(db2.State(ctx, "dataset"), "akas") {
		t.Fatal("marked as imported with its titles in the language")
	}
}
