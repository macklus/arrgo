package wikidata

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/macklus/arrgo/internal/core"
)

func row(item, k, v string) string {
	return `{"item":{"type":"uri","value":"http://www.wikidata.org/entity/` + item + `"},"k":{"type":"literal","value":"` + k +
		`"},"v":{"type":"literal","value":"` + v + `"}}`
}

func gameAnswer(rows ...string) string {
	return `{"head":{"vars":["item","k","v"]},"results":{"bindings":[` + strings.Join(rows, ",") + `]}}`
}

const ent = "http://www.wikidata.org/entity/"

// botw is the SPARQL answer for Breath of the Wild (Q17185964).
var botw = []string{
	row("Q17185964", "label", "The Legend of Zelda: Breath of the Wild"),
	row("Q17185964", "label_mul", "The Legend of Zelda: Breath of the Wild"),
	row("Q17185964", "alias", "BotW"),
	row("Q17185964", "alias", "Zelda: Breath of the Wild"),
	row("Q17185964", "date", "2017-03-03T00:00:00Z#11"),
	row("Q17185964", "date", "2018-01-01T00:00:00Z#9"),
	row("Q17185964", "platform", ent+"Q19610114"),
	row("Q17185964", "platform", ent+"Q56942"),
	row("Q17185964", "platform", ent+"Q122761124"), // Switch 2: ignored
	row("Q17185964", "platform", ent+"Q99999999"),  // unknown: ignored
	row("Q17185964", "developer", "Nintendo EPD"),
	row("Q17185964", "developer", "Monolith Soft"),
	row("Q17185964", "publisher", "Nintendo"),
	row("Q17185964", "genre", "action-adventure game"),
	row("Q17185964", "genre", "role-playing video game"),
	row("Q17185964", "igdb", "the-legend-of-zelda-breath-of-the-wild"),
}

// gamesServer fakes both the MediaWiki API (/w/api.php) and the SPARQL endpoint (/sparql).
func gamesServer(t *testing.T, queries *[]string) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Header.Get("User-Agent"), "arrgo/") {
			t.Errorf("user agent %q", r.Header.Get("User-Agent"))
		}
		qv := r.URL.Query()
		switch r.URL.Path {
		case "/w/api.php":
			if qv.Get("action") != "wbsearchentities" || qv.Get("type") != "item" || qv.Get("language") != "en" || qv.Get("limit") != "20" {
				t.Errorf("search %s", r.URL.RawQuery)
			}
			switch qv.Get("search") {
			case "breath of the wild":
				// a game, a fan mod (not a game for the query), another game, a PC game
				io.WriteString(w, `{"search":[{"id":"Q17185964"},{"id":"Q114273433"},{"id":"Q64577191"},{"id":"Q1"}]}`)
			default:
				io.WriteString(w, `{"search":[]}`)
			}
		case "/sparql":
			if r.Header.Get("Accept") != "application/sparql-results+json" || qv.Get("format") != "json" {
				t.Errorf("accept %q format %q", r.Header.Get("Accept"), qv.Get("format"))
			}
			q := qv.Get("query")
			*queries = append(*queries, q)
			var rows []string
			if strings.Contains(q, "wd:Q17185964") {
				rows = append(rows, botw...)
			}
			if strings.Contains(q, "wd:Q64577191") {
				rows = append(rows, row("Q64577191", "label_mul", "The Legend of Zelda: Tears of the Kingdom"),
					row("Q64577191", "date", "2023-05-12T00:00:00Z#11"), row("Q64577191", "platform", ent+"Q19610114"))
			}
			if strings.Contains(q, "wd:Q1 ") || strings.Contains(q, "wd:Q1 }") {
				rows = append(rows, row("Q1", "label", "Some PC Game"), row("Q1", "date", "2017-06-00T00:00:00Z#10"),
					row("Q1", "platform", ent+"Q1406"), row("Q1", "steam", "12345"),
					row("Q1", "image", "http://commons.wikimedia.org/wiki/Special:FilePath/Some%20Game%20cover.png"))
			}
			io.WriteString(w, gameAnswer(rows...))
		default:
			http.NotFound(w, r)
		}
	}))
}

func gamesClient(url string) *GameClient {
	c := NewGames(url+"/sparql", nil, nil)
	c.APIURL = url + "/w/api.php"
	c.G.Interval = 0
	return c
}

func TestGamesLookup(t *testing.T) {
	var qs []string
	srv := gamesServer(t, &qs)
	defer srv.Close()
	c := gamesClient(srv.URL)
	res, err := c.Lookup(context.Background(), core.Query{Kind: core.KindGame, Text: "breath of the wild"})
	if err != nil {
		t.Fatal(err)
	}
	if len(res) != 3 || res[0].IDs["wikidata"] != "Q17185964" || res[1].IDs["wikidata"] != "Q64577191" || res[2].IDs["wikidata"] != "Q1" {
		t.Fatalf("results %+v", res)
	}
	if len(qs) != 1 || !strings.Contains(qs[0], "wd:Q114273433") || !strings.Contains(qs[0], "wdt:P279* wd:Q7889") ||
		!strings.Contains(qs[0], "wd:Q1066707") {
		t.Fatalf("queries %v", qs)
	}
	if res[1].Title != "The Legend of Zelda: Tears of the Kingdom" || res[1].Extra["platform"] != "switch" {
		t.Fatalf("mul label / single platform %+v", res[1])
	}
	pc := res[2]
	if pc.Year != 2017 || pc.Extra["release_date"] != "" || pc.IDs["steam"] != "12345" ||
		pc.ImageRefs["poster"] != "https://commons.wikimedia.org/wiki/Special:FilePath/Some%20Game%20cover.png?width=600" {
		t.Fatalf("pc game %+v", pc)
	}

	res, err = c.Lookup(context.Background(), core.Query{Kind: core.KindGame, Text: "breath of the wild", Platform: "wiiu"})
	if err != nil {
		t.Fatal(err)
	}
	if len(res) != 1 || res[0].IDs["wikidata"] != "Q17185964" || res[0].Extra["platform"] != "wiiu" {
		t.Fatalf("platform filter %+v", res)
	}

	res, err = c.Lookup(context.Background(), core.Query{Kind: core.KindGame, Text: "breath of the wild", Year: 2022})
	if err != nil {
		t.Fatal(err)
	}
	if len(res) != 1 || res[0].IDs["wikidata"] != "Q64577191" {
		t.Fatalf("year filter %+v", res)
	}

	res, err = c.Lookup(context.Background(), core.Query{Kind: core.KindGame, Text: "nothing"})
	if err != nil || len(res) != 0 {
		t.Fatalf("empty search %v %v", res, err)
	}
}

func TestGamesGet(t *testing.T) {
	var qs []string
	srv := gamesServer(t, &qs)
	defer srv.Close()
	c := gamesClient(srv.URL)
	e, err := c.Get(context.Background(), core.KindGame, "Q17185964")
	if err != nil {
		t.Fatal(err)
	}
	if e.Kind != core.KindGame || e.Title != "The Legend of Zelda: Breath of the Wild" || e.Year != 2017 {
		t.Fatalf("entity %+v", e)
	}
	want := map[string]string{
		"release_date": "2017-03-03",
		"platforms":    "switch,wiiu",
		"developer":    "Nintendo EPD, Monolith Soft",
		"publisher":    "Nintendo",
		"genres":       "action-adventure game, role-playing video game",
		"alt_titles":   "BotW|Zelda: Breath of the Wild",
	}
	for k, v := range want {
		if e.Extra[k] != v {
			t.Errorf("Extra[%s] = %q, want %q", k, e.Extra[k], v)
		}
	}
	if e.Extra["platform"] != "" || e.Extra["tags"] != "" {
		t.Errorf("extra %v", e.Extra)
	}
	if e.IDs["wikidata"] != "Q17185964" || e.IDs["igdb"] != "the-legend-of-zelda-breath-of-the-wild" || e.IDs["steam"] != "" {
		t.Errorf("ids %v", e.IDs)
	}
	if len(qs) != 1 || !strings.Contains(qs[0], "VALUES ?item { wd:Q17185964 }") {
		t.Errorf("query %v", qs)
	}

	if _, err := c.Get(context.Background(), core.KindGame, "Q42"); !errors.Is(err, core.ErrNotFound) {
		t.Errorf("not a game: %v", err)
	}
	if _, err := c.Get(context.Background(), core.KindGame, `Q1 } DELETE {`); !errors.Is(err, core.ErrNotFound) {
		t.Errorf("bad id: %v", err)
	}
	if len(qs) != 2 {
		t.Errorf("bad id sent a query: %v", qs)
	}
	if c.IDKey() != "wikidata" || c.Name() != "wikidata-games" {
		t.Errorf("name %s key %s", c.Name(), c.IDKey())
	}
}

func TestPlatformQIDsAreKnownSlugs(t *testing.T) {
	known := map[string]bool{"": true}
	for _, p := range []string{"pc", "mac", "linux", "dos", "ps1", "ps2", "ps3", "ps4", "ps5", "psp", "psvita", "xbox", "x360",
		"xone", "xsx", "switch", "wiiu", "wii", "gc", "n64", "snes", "nes", "gb", "gbc", "gba", "nds", "3ds", "genesis", "segacd",
		"32x", "sms", "gg", "saturn", "dreamcast", "pce", "neogeo", "ngp", "arcade", "atari2600", "atari7800", "lynx", "jaguar",
		"3do", "ws", "amiga", "c64", "msx", "zx"} {
		known[p] = true
	}
	for q, s := range platformQIDs {
		if !known[s] || !qidRE.MatchString(q) {
			t.Errorf("%s → %q", q, s)
		}
	}
}

func TestEnrichGame(t *testing.T) {
	var qs []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query().Get("query")
		qs = append(qs, q)
		b := func(p, v string) string {
			return `{"item":{"type":"uri","value":"` + ent + `Q17185964"},"prop":{"type":"uri","value":"http://www.wikidata.org/prop/direct/` +
				p + `"},"v":{"type":"literal","value":"` + v + `"}}`
		}
		// label rows carry the labelled item (?x) and the label language
		l := func(p, x, lang, v string) string {
			return `{"item":{"type":"uri","value":"` + ent + `Q17185964"},"prop":{"type":"uri","value":"http://www.wikidata.org/prop/direct/` +
				p + `"},"x":{"type":"uri","value":"` + ent + x + `"},"v":{"xml:lang":"` + lang + `","type":"literal","value":"` + v + `"}}`
		}
		if strings.Contains(q, `wdt:P1733 "12345"`) || strings.Contains(q, "VALUES ?item { wd:Q17185964 }") {
			io.WriteString(w, `{"results":{"bindings":[`+strings.Join([]string{b("P1733", "12345"), b("P5794", "botw"),
				b("P400", ent+"Q19610114"), b("P400", ent+"Q56942"), l("P178", "Q2", "mul", "EPD"), l("P178", "Q2", "en", "Nintendo EPD"),
				l("P123", "Q3", "mul", "Nintendo"), l("P136", "Q4", "en", "action-adventure game"), l("P136", "Q5", "en", "open world")}, ",")+`]}}`)
			return
		}
		io.WriteString(w, `{"results":{"bindings":[]}}`)
	}))
	defer srv.Close()
	c := client(srv.URL)

	e := &core.Entity{Kind: core.KindGame, IDs: map[string]string{"steam": "12345"}, Extra: map[string]string{"publisher": "keep"}}
	if err := c.Enrich(context.Background(), e); err != nil {
		t.Fatal(err)
	}
	if e.IDs["wikidata"] != "Q17185964" || e.IDs["igdb"] != "botw" || e.IDs["steam"] != "12345" {
		t.Fatalf("ids %v", e.IDs)
	}
	if e.Extra["platforms"] != "switch,wiiu" || e.Extra["developer"] != "Nintendo EPD" || e.Extra["publisher"] != "keep" ||
		e.Extra["genres"] != "action-adventure game, open world" {
		t.Fatalf("extra %v", e.Extra)
	}
	if !strings.Contains(qs[0], "wdt:P400") || !strings.Contains(qs[0], "wdt:P1733") || !strings.Contains(qs[0], `hint:optimizer "None"`) {
		t.Fatalf("query %s", qs[0])
	}

	e = &core.Entity{Kind: core.KindGame, IDs: map[string]string{"wikidata": "Q17185964"}}
	if err := c.Enrich(context.Background(), e); err != nil {
		t.Fatal(err)
	}
	if e.IDs["steam"] != "12345" || e.IDs["igdb"] != "botw" {
		t.Fatalf("ids from qid %v", e.IDs)
	}

	// games without a usable id, and wikidata ids on other kinds, send nothing
	qs = nil
	for _, e := range []*core.Entity{
		{Kind: core.KindGame},
		{Kind: core.KindGame, IDs: map[string]string{"wikidata": "Q1 } DELETE {"}},
		{Kind: core.KindMovie, IDs: map[string]string{"wikidata": "Q17185964"}},
	} {
		if err := c.Enrich(context.Background(), e); err != nil {
			t.Fatal(err)
		}
	}
	if len(qs) != 0 {
		t.Fatalf("queries sent: %v", qs)
	}
}
