package wikidata

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/macklus/arrgo/internal/core"
)

func binding(p, v string) string {
	return `{"prop":{"type":"uri","value":"http://www.wikidata.org/prop/direct/` + p + `"},"v":{"type":"literal","value":"` + v + `"}}`
}

func answer(rows ...string) string {
	return `{"head":{"vars":["prop","v"]},"results":{"bindings":[` + strings.Join(rows, ",") + `]}}`
}

func server(t *testing.T, queries *[]string) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Accept") != "application/sparql-results+json" || r.URL.Query().Get("format") != "json" {
			t.Errorf("accept %q format %q", r.Header.Get("Accept"), r.URL.Query().Get("format"))
		}
		if !strings.HasPrefix(r.Header.Get("User-Agent"), "arrgo/") {
			t.Errorf("user agent %q", r.Header.Get("User-Agent"))
		}
		q := r.URL.Query().Get("query")
		*queries = append(*queries, q)
		switch {
		case strings.Contains(q, `wdt:P345 "tt0903747"`):
			io.WriteString(w, answer(binding("P345", "tt0903747"), binding("P4983", "1396"), binding("P4835", "81189"),
				binding("P8600", "169"), binding("P4835", "99999")))
		case strings.Contains(q, `wdt:P436 "rg1"`):
			io.WriteString(w, answer(binding("P436", "rg1"), binding("P1954", "21491"), binding("P434", "a1")))
		case strings.Contains(q, `wdt:P648 "OL27482W"`):
			io.WriteString(w, answer(binding("P648", "OL27482W"), binding("P212", "978-0-395-47690-1")))
		default:
			io.WriteString(w, answer())
		}
	}))
}

func client(url string) *Client {
	c := New(url, nil, nil)
	c.G.Interval = 0
	return c
}

func TestTVFromIMDb(t *testing.T) {
	var qs []string
	srv := server(t, &qs)
	defer srv.Close()
	e := &core.Entity{Kind: core.KindTV, IDs: map[string]string{"imdb": "tt0903747", "tmdb": "1396", "tvmaze": "keep"}}
	if err := client(srv.URL).Enrich(context.Background(), e); err != nil {
		t.Fatal(err)
	}
	if e.IDs["tvdb"] != "81189" || e.IDs["tmdb"] != "1396" || e.IDs["tvmaze"] != "keep" {
		t.Fatalf("ids %v", e.IDs)
	}
	if len(qs) != 1 || !strings.Contains(qs[0], "wdt:P4983") || strings.Contains(qs[0], "wdt:P4947") {
		t.Fatalf("query %v", qs)
	}
}

func TestMovieKeyedOnTMDBProperty(t *testing.T) {
	q := query(&core.Entity{Kind: core.KindMovie, IDs: map[string]string{"tmdb": "603"}})
	if !strings.Contains(q, `?item wdt:P4947 "603"`) {
		t.Fatalf("query %s", q)
	}
	q = query(&core.Entity{Kind: core.KindTV, IDs: map[string]string{"tmdb": "1396"}})
	if !strings.Contains(q, `?item wdt:P4983 "1396"`) {
		t.Fatalf("query %s", q)
	}
}

func TestMusicArtistGoesToExtra(t *testing.T) {
	var qs []string
	srv := server(t, &qs)
	defer srv.Close()
	e := &core.Entity{Kind: core.KindMusic, IDs: map[string]string{"mbid": "rg1"}}
	if err := client(srv.URL).Enrich(context.Background(), e); err != nil {
		t.Fatal(err)
	}
	if e.IDs["discogs"] != "21491" || e.Extra["artist_mbid"] != "a1" || e.IDs["artist_mbid"] != "" {
		t.Fatalf("ids %v extra %v", e.IDs, e.Extra)
	}
	if !strings.Contains(qs[0], "wdt:P175/wdt:P434") {
		t.Fatalf("query %s", qs[0])
	}
}

func TestBookFromOLID(t *testing.T) {
	var qs []string
	srv := server(t, &qs)
	defer srv.Close()
	e := &core.Entity{Kind: core.KindBook, IDs: map[string]string{"olid": "OL27482W"}}
	if err := client(srv.URL).Enrich(context.Background(), e); err != nil {
		t.Fatal(err)
	}
	if e.IDs["isbn"] != "9780395476901" {
		t.Fatalf("ids %v", e.IDs)
	}
}

func TestSkipsWithoutUsableID(t *testing.T) {
	var qs []string
	srv := server(t, &qs)
	defer srv.Close()
	c := client(srv.URL)
	for _, e := range []*core.Entity{
		{Kind: core.KindMovie},
		{Kind: core.KindMovie, IDs: map[string]string{"mbid": "rg1"}},          // not a movie id
		{Kind: core.KindBook, IDs: map[string]string{"isbn": "9780547928227"}}, // isbn is never a lookup key
		{Kind: core.KindTV, IDs: map[string]string{"imdb": `tt1" } DELETE {`}}, // unsafe literal
	} {
		if err := c.Enrich(context.Background(), e); err != nil {
			t.Fatal(err)
		}
	}
	if len(qs) != 0 {
		t.Fatalf("queries sent: %v", qs)
	}
}
