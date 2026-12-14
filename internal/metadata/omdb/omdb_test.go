package omdb

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/metadata"
)

const matrix = `{"Title":"The Matrix","Year":"1999","Rated":"R","Runtime":"136 min",
"Plot":"A computer hacker learns the true nature of reality.","Awards":"Won 4 Oscars. 42 wins & 52 nominations total",
"Poster":"https://m.media-amazon.com/images/M/matrix.jpg",
"Ratings":[{"Source":"Internet Movie Database","Value":"8.7/10"},{"Source":"Rotten Tomatoes","Value":"83%"},{"Source":"Metacritic","Value":"73/100"}],
"Metascore":"73","imdbRating":"8.7","imdbVotes":"2,141,934","imdbID":"tt0133093","Type":"movie","Response":"True"}`

func server(t *testing.T, calls *int) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*calls++
		if r.URL.Query().Get("apikey") != "k1" {
			t.Errorf("apikey %q", r.URL.Query().Get("apikey"))
		}
		switch r.URL.Query().Get("i") {
		case "tt0133093":
			io.WriteString(w, matrix)
		case "tt0000404":
			io.WriteString(w, `{"Response":"False","Error":"Movie not found!"}`)
		case "tt0000429":
			io.WriteString(w, `{"Response":"False","Error":"Request limit reached!"}`)
		case "tt0000401":
			w.WriteHeader(http.StatusUnauthorized)
			io.WriteString(w, `{"Response":"False","Error":"Invalid API key!"}`)
		default:
			t.Errorf("unexpected query %s", r.URL.RawQuery)
		}
	}))
}

func client(url string) *Client {
	c := New(url+"/", nil, func(f string) string {
		if f == "api_key" {
			return "k1"
		}
		return ""
	})
	c.G.Interval = 0
	return c
}

func TestEnrichFillsOnlyMissing(t *testing.T) {
	var calls int
	srv := server(t, &calls)
	defer srv.Close()
	e := &core.Entity{Kind: core.KindMovie, Overview: "Kept", IDs: map[string]string{"imdb": "tt0133093"},
		Extra: map[string]string{"rated": "16"}}
	if err := client(srv.URL).Enrich(context.Background(), e); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"rating_imdb": "8.7", "imdb_votes": "2141934", "rating_rt": "83%", "rating_metacritic": "73",
		"rated": "16", "awards": "Won 4 Oscars. 42 wins & 52 nominations total",
	}
	for k, v := range want {
		if e.Extra[k] != v {
			t.Errorf("%s = %q, want %q", k, e.Extra[k], v)
		}
	}
	if e.Overview != "Kept" || e.ImageRefs["poster"] != "https://m.media-amazon.com/images/M/matrix.jpg" {
		t.Fatalf("overview %q images %v", e.Overview, e.ImageRefs)
	}
	empty := &core.Entity{Kind: core.KindTV, IDs: map[string]string{"imdb": "tt0133093"}}
	if err := client(srv.URL).Enrich(context.Background(), empty); err != nil || !strings.HasPrefix(empty.Overview, "A computer hacker") {
		t.Fatalf("overview %q err %v", empty.Overview, err)
	}
}

func TestSkipAndErrors(t *testing.T) {
	var calls int
	srv := server(t, &calls)
	defer srv.Close()
	c := client(srv.URL)
	ctx := context.Background()
	if err := c.Enrich(ctx, &core.Entity{Kind: core.KindMovie, IDs: map[string]string{"tmdb": "603"}}); err != nil || calls != 0 {
		t.Fatalf("no imdb id: err %v calls %d", err, calls)
	}
	nf := &core.Entity{Kind: core.KindMovie, IDs: map[string]string{"imdb": "tt0000404"}}
	if err := c.Enrich(ctx, nf); err != nil || nf.Extra != nil {
		t.Fatalf("not found: err %v extra %v", err, nf.Extra)
	}
	if err := c.Enrich(ctx, &core.Entity{Kind: core.KindMovie, IDs: map[string]string{"imdb": "tt0000429"}}); err == nil || !strings.Contains(err.Error(), "Request limit") {
		t.Fatalf("limit: %v", err)
	}
	if err := c.Enrich(ctx, &core.Entity{Kind: core.KindMovie, IDs: map[string]string{"imdb": "tt0000401"}}); err == nil {
		t.Fatal("invalid key should fail")
	}
	none := New(srv.URL, nil, func(string) string { return "" })
	if err := none.Enrich(ctx, &core.Entity{Kind: core.KindMovie, IDs: map[string]string{"imdb": "tt0133093"}}); !errors.Is(err, metadata.ErrNotConfigured) {
		t.Fatalf("not configured: %v", err)
	}
}
