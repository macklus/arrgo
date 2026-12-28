package tmdb

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/store"
)

// Fake answers a tiny subset of the TMDB API.
func Fake(t testing.TB, calls *int) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls != nil {
			*calls++
		}
		if r.URL.Query().Get("api_key") != "k" && r.Header.Get("Authorization") != "Bearer a.b.c" {
			w.WriteHeader(401)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/search/movie":
			io.WriteString(w, `{"results":[{"id":438631,"title":"Dune","original_title":"Dune","release_date":"2021-09-15","poster_path":"/p.jpg"}]}`)
		case "/movie/438631":
			io.WriteString(w, `{"id":438631,"title":"Dune","release_date":"2021-09-15","runtime":155,"imdb_id":"tt1160419","status":"Released","belongs_to_collection":{"id":726871,"name":"Dune Collection"},
				"alternative_titles":{"titles":[{"title":"Duna"}]},
				"release_dates":{"results":[{"iso_3166_1":"ES","release_dates":[{"type":3,"release_date":"2021-09-17T00:00:00.000Z"},{"type":4,"release_date":"2021-12-02T00:00:00.000Z"}]},
					{"iso_3166_1":"US","release_dates":[{"type":1,"release_date":"2021-09-03T00:00:00.000Z"},{"type":2,"release_date":"2021-10-21T00:00:00.000Z"},{"type":6,"release_date":"2022-01-01T00:00:00.000Z"}]},
					{"iso_3166_1":"FR","release_dates":[{"type":1,"release_date":"2021-09-03T00:00:00.000Z"}]}]},
				"translations":{"translations":[{"iso_3166_1":"MX","iso_639_1":"es","data":{"title":"Duna (MX)","overview":"Sinopsis MX"}},
					{"iso_3166_1":"ES","iso_639_1":"es","data":{"title":"Dune (ES)","overview":"Sinopsis"}},
					{"iso_3166_1":"FR","iso_639_1":"fr","data":{"title":"","overview":"Résumé"}}]}}`)
		case "/movie/438631/translations":
			io.WriteString(w, `{"translations":[{"iso_3166_1":"ES","iso_639_1":"es","data":{"title":"Dune (ES)"}}]}`)
		case "/search/tv":
			io.WriteString(w, `{"results":[{"id":1399,"name":"Show","first_air_date":"2011-04-17"}]}`)
		case "/tv/1399":
			io.WriteString(w, `{"id":1399,"name":"Show","first_air_date":"2011-04-17","external_ids":{"imdb_id":"tt0944947","tvdb_id":121361},
				"seasons":[{"season_number":0,"episode_count":1},{"season_number":1,"episode_count":2}]}`)
		case "/tv/1399/season/0":
			io.WriteString(w, `{"episodes":[{"season_number":0,"episode_number":1,"name":"Special","air_date":"2011-01-01"}]}`)
		case "/tv/1399/season/1":
			io.WriteString(w, `{"episodes":[{"season_number":1,"episode_number":1,"name":"Pilot","air_date":"2011-04-17"},
				{"season_number":1,"episode_number":2,"name":"Two","air_date":"2011-04-24"}]}`)
		case "/find/tt1160419":
			io.WriteString(w, `{"movie_results":[{"id":438631,"title":"Dune","release_date":"2021-09-15"}]}`)
		default:
			w.WriteHeader(404)
		}
	}))
}

func TestMovieLookupAndGetWithCache(t *testing.T) {
	calls := 0
	srv := Fake(t, &calls)
	defer srv.Close()
	db, err := store.OpenMigrated(context.Background(), filepath.Join(t.TempDir(), "cache.db"), "cache")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	c := &Client{BaseURL: srv.URL, Key: func() string { return "k" }, Cache: store.Cache{DB: db}}
	ctx := context.Background()
	res, err := c.Lookup(ctx, core.Query{Kind: core.KindMovie, Text: "dune", Year: 2021})
	if err != nil || len(res) != 1 || res[0].Title != "Dune" || res[0].Year != 2021 || res[0].IDs["tmdb"] != "438631" {
		t.Fatalf("lookup: %+v %v", res, err)
	}
	if res[0].ImageRefs["poster"] != ImageBase+"w342/p.jpg" {
		t.Fatalf("poster ref %q", res[0].ImageRefs["poster"])
	}
	e, err := c.Get(ctx, core.KindMovie, "438631")
	if err != nil || e.IDs["imdb"] != "tt1160419" || e.Extra["runtime"] != "155" || e.Extra["alt_titles"] != "Duna" || e.Extra["collection"] != "Dune Collection" {
		t.Fatalf("get: %+v %v", e, err)
	}
	before := calls
	c.Get(ctx, core.KindMovie, "438631")
	if calls != before {
		t.Fatal("second Get should come from cache.db")
	}
	if res, err := c.Lookup(ctx, core.Query{Kind: core.KindMovie, Text: "tt1160419"}); err != nil || len(res) != 1 {
		t.Fatalf("imdb lookup: %+v %v", res, err)
	}
}

func TestTVAndBearer(t *testing.T) {
	srv := Fake(t, nil)
	defer srv.Close()
	c := &Client{BaseURL: srv.URL, Key: func() string { return "a.b.c" }}
	e, err := c.Get(context.Background(), core.KindTV, "1399")
	if err != nil {
		t.Fatal(err)
	}
	if e.IDs["tvdb"] != "121361" || len(e.Children) != 3 || e.Children[2].Extra["absolute"] != "2" {
		t.Fatalf("series: %+v", e)
	}
}

func TestNotConfigured(t *testing.T) {
	c := &Client{Key: func() string { return "" }}
	if _, err := c.Lookup(context.Background(), core.Query{Kind: core.KindMovie, Text: "x"}); err == nil {
		t.Fatal("no key must fail")
	}
}

// The library language puts the translated title apart: the provider title stays (releases
// are named like that) and becomes an alternative to match.
func TestLocalTitle(t *testing.T) {
	srv := Fake(t, nil)
	defer srv.Close()
	ctx := context.Background()
	lang := "es-ES"
	c := &Client{BaseURL: srv.URL, Key: func() string { return "k" }, Language: func() string { return lang }}
	e, err := c.Get(ctx, core.KindMovie, "438631")
	if err != nil || e.Title != "Dune" || e.Extra["local_title"] != "Dune (ES)" || e.Overview != "Sinopsis" || e.Extra["local_language"] != "es-ES" {
		t.Fatalf("es-ES: %+v %v", e, err)
	}
	lang = "es" // no region: any Spanish translation
	if e, _ := c.Get(ctx, core.KindMovie, "438631"); e.Extra["local_title"] == "" {
		t.Fatal("es without region")
	}
	lang = "fr-FR" // a translation without title keeps the original
	if e, _ := c.Get(ctx, core.KindMovie, "438631"); e.Extra["local_title"] != "" || e.Overview != "Résumé" {
		t.Fatalf("fr: %+v", e)
	}
	lang = ""
	if e, _ := c.Get(ctx, core.KindMovie, "438631"); e.Extra["local_title"] != "" {
		t.Fatal("no language, no local title")
	}
	lang = "es-ES"
	if title, err := c.LocalTitle(ctx, core.KindMovie, "438631"); err != nil || title != "Dune (ES)" {
		t.Fatalf("LocalTitle %q %v", title, err)
	}
}

// Release dates by country: the first theatrical (else limited) release, digital and physical;
// premieres and TV airings are left out, and a country with none of them is not kept.
func TestReleaseDates(t *testing.T) {
	srv := Fake(t, nil)
	defer srv.Close()
	c := &Client{BaseURL: srv.URL, Key: func() string { return "k" }}
	e, err := c.Get(context.Background(), core.KindMovie, "438631")
	if err != nil {
		t.Fatal(err)
	}
	rd := core.ParseReleaseDates(e.Extra[core.ExtraReleaseDates])
	want := core.ReleaseDates{"ES": {Theatrical: "2021-09-17", Digital: "2021-12-02"}, "US": {Theatrical: "2021-10-21"}}
	if len(rd) != len(want) || rd["ES"] != want["ES"] || rd["US"] != want["US"] {
		t.Fatalf("release dates %+v", rd)
	}
	if core.ParseReleaseDates("2021-09-17") != nil || core.ReleaseDates(nil).Encode() != "" {
		t.Fatal("parse or encode of nothing")
	}
}

// Searched in a library language, a result keeps TMDB's default title and carries the
// translation as local_title; one with no translation (TMDB answers its original title) has
// none, so the default (English) title is shown; one found only by its translated title is
// added.
func TestLookupInLanguage(t *testing.T) {
	langs := []string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lang := r.URL.Query().Get("language")
		langs = append(langs, lang)
		w.Header().Set("Content-Type", "application/json")
		if lang == "es-ES" {
			io.WriteString(w, `{"results":[{"id":238,"title":"El padrino","original_title":"The Godfather","original_language":"en"},
				{"id":129,"title":"千と千尋の神隠し","original_title":"千と千尋の神隠し","original_language":"ja"},
				{"id":999,"title":"Solo en español","original_title":"Solo en español","original_language":"es"}]}`)
			return
		}
		io.WriteString(w, `{"results":[{"id":238,"title":"The Godfather","original_title":"The Godfather","original_language":"en"},
			{"id":129,"title":"Spirited Away","original_title":"千と千尋の神隠し","original_language":"ja"}]}`)
	}))
	defer srv.Close()
	c := &Client{BaseURL: srv.URL, Key: func() string { return "k" }}
	res, err := c.Lookup(context.Background(), core.Query{Kind: core.KindMovie, Text: "padrino", Language: "es-ES"})
	if err != nil || len(res) != 3 {
		t.Fatalf("lookup: %+v %v", res, err)
	}
	if res[0].Title != "The Godfather" || res[0].Extra["local_title"] != "El padrino" || res[0].Extra["local_language"] != "es-ES" {
		t.Errorf("translated: %+v", res[0])
	}
	if res[1].Title != "Spirited Away" || res[1].Extra["local_title"] != "" {
		t.Errorf("no translation: %+v", res[1])
	}
	if res[2].IDs["tmdb"] != "999" || res[2].Title != "Solo en español" {
		t.Errorf("found by its translation only: %+v", res[2])
	}
	langs = nil
	if _, err := c.Lookup(context.Background(), core.Query{Kind: core.KindMovie, Text: "padrino", Language: "en-US"}); err != nil || len(langs) != 1 || langs[0] != "" {
		t.Errorf("English asks once, in the default language: %v %v", langs, err)
	}
}
