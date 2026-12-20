package animelists

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/macklus/arrgo/internal/core"
)

const listJSON = `[ {
  "type" : "TV", "anidb_id" : 1, "anilist_id" : 290, "anime-planet_id" : "crest-of-the-stars", "imdb_id" : [ "tt0286390" ],
  "kitsu_id" : 265, "mal_id" : 290, "themoviedb_id" : { "tv" : 26209 }, "tvdb_id" : 72025, "season" : { "tvdb" : 1, "tmdb" : 1 }
}, {
  "type" : "OVA", "anidb_id" : 2, "anilist_id" : 300, "imdb_id" : [ "tt0102847" ], "mal_id" : 300,
  "themoviedb_id" : { "tv" : 62913 }, "tvdb_id" : 70973, "season" : { "tvdb" : 1, "tmdb" : 1 }
}, {
  "type" : "OVA", "anidb_id" : 3, "anilist_id" : 1225, "imdb_id" : [ "tt0102847" ], "mal_id" : 1225,
  "themoviedb_id" : { "tv" : 62913 }, "tvdb_id" : 70973, "season" : { "tvdb" : 2, "tmdb" : 2 }
}, {
  "type" : "MOVIE", "anidb_id" : 7, "anilist_id" : 164, "imdb_id" : [ "tt0119698" ], "mal_id" : 164, "themoviedb_id" : { "movie" : [ 128 ] }
}, {
  "type" : "TV", "anilist_id" : 999, "mal_id" : 999
} ]`

func server(hits *int) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*hits++
		io.WriteString(w, listJSON)
	}))
}

func TestEnrich(t *testing.T) {
	hits := 0
	srv := server(&hits)
	defer srv.Close()
	c := New(srv.URL, nil, nil)
	cases := []struct {
		name string
		in   core.Entity
		want map[string]string
	}{
		{"from anidb", core.Entity{Kind: core.KindTV, IDs: map[string]string{"anidb": "1"}},
			map[string]string{"anidb": "1", "mal": "290", "anilist": "290", "tvdb": "72025", "tmdb": "26209", "imdb": "tt0286390"}},
		{"from mal keeps existing ids", core.Entity{Kind: core.KindTV, IDs: map[string]string{"mal": "1225", "tvdb": "11"}},
			map[string]string{"anidb": "3", "mal": "1225", "anilist": "1225", "tvdb": "11", "tmdb": "62913", "imdb": "tt0102847"}},
		{"shared tvdb id picks the first season", core.Entity{Kind: core.KindTV, IDs: map[string]string{"tvdb": "70973"}},
			map[string]string{"anidb": "2", "mal": "300", "anilist": "300", "tvdb": "70973", "tmdb": "62913", "imdb": "tt0102847"}},
		{"movie by tmdb", core.Entity{Kind: core.KindMovie, IDs: map[string]string{"tmdb": "128"}},
			map[string]string{"anidb": "7", "mal": "164", "anilist": "164", "tmdb": "128", "imdb": "tt0119698"}},
		{"tmdb movie id is not a tv id", core.Entity{Kind: core.KindTV, IDs: map[string]string{"tmdb": "128"}},
			map[string]string{"tmdb": "128"}},
		{"unknown id", core.Entity{Kind: core.KindTV, IDs: map[string]string{"anidb": "424242"}},
			map[string]string{"anidb": "424242"}},
	}
	for _, tc := range cases {
		e := tc.in
		if err := c.Enrich(context.Background(), &e); err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if !reflect.DeepEqual(e.IDs, tc.want) {
			t.Errorf("%s: got %v want %v", tc.name, e.IDs, tc.want)
		}
	}
	if hits != 1 {
		t.Fatalf("the mapping was downloaded %d times", hits)
	}
}

func TestEnrichWithoutIDs(t *testing.T) {
	hits := 0
	srv := server(&hits)
	defer srv.Close()
	e := core.Entity{Kind: core.KindTV, Title: "Something", IDs: map[string]string{"tvmaze": "5"}}
	if err := New(srv.URL, nil, nil).Enrich(context.Background(), &e); err != nil || hits != 0 || len(e.IDs) != 1 {
		t.Fatalf("enrich without anime ids: %v, %d downloads, %v", err, hits, e.IDs)
	}
}
