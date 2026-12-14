package trakt

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/metadata"
)

func client(url string) *Client {
	c := New(url, nil, func(f string) string {
		if f == "client_id" {
			return "cid"
		}
		return ""
	})
	c.G.Interval = 0
	return c
}

func checkHeaders(t *testing.T, r *http.Request) {
	if r.Header.Get("trakt-api-version") != "2" || r.Header.Get("trakt-api-key") != "cid" {
		t.Errorf("headers version %q key %q", r.Header.Get("trakt-api-version"), r.Header.Get("trakt-api-key"))
	}
}

func TestListMapsMoviesAndShows(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		checkHeaders(t, r)
		if r.URL.Path != "/users/sean/lists/star-wars/items" || r.URL.Query().Get("page") != "1" || r.URL.Query().Get("limit") != "100" {
			t.Errorf("request %s", r.URL)
		}
		io.WriteString(w, `[
			{"rank":1,"id":101,"listed_at":"2024-01-01T00:00:00.000Z","type":"movie",
			 "movie":{"title":"Star Wars","year":1977,"ids":{"trakt":1,"slug":"star-wars-1977","imdb":"tt0076759","tmdb":11}}},
			{"rank":2,"id":102,"listed_at":"2024-01-01T00:00:00.000Z","type":"show",
			 "show":{"title":"The Mandalorian","year":2019,"ids":{"trakt":2,"slug":"the-mandalorian","tvdb":361753,"imdb":"tt8111088","tmdb":82856}}},
			{"rank":3,"id":103,"type":"episode","episode":{"season":1,"number":1,"title":"Chapter 1"},
			 "show":{"title":"The Mandalorian","year":2019,"ids":{"trakt":2}}},
			{"rank":4,"id":104,"type":"person","person":{"name":"Mark Hamill","ids":{"trakt":5}}}
		]`)
	}))
	defer srv.Close()
	res, err := client(srv.URL).List(context.Background(), "sean", "star-wars")
	if err != nil || len(res) != 2 {
		t.Fatalf("list %+v %v", res, err)
	}
	m, s := res[0], res[1]
	if m.Kind != core.KindMovie || m.Title != "Star Wars" || m.Year != 1977 || m.IDs["tmdb"] != "11" || m.IDs["imdb"] != "tt0076759" || m.IDs["trakt"] != "1" || m.IDs["tvdb"] != "" {
		t.Fatalf("movie %+v", m)
	}
	if s.Kind != core.KindTV || s.IDs["tvdb"] != "361753" || s.IDs["tmdb"] != "82856" {
		t.Fatalf("show %+v", s)
	}
}

// pagedServer serves total entries of path in pages, wrapped or not.
func pagedServer(t *testing.T, path string, total int, wrapped bool, pages *[]int) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		checkHeaders(t, r)
		if r.URL.Path != path {
			t.Errorf("path %s", r.URL.Path)
			w.WriteHeader(404)
			return
		}
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		*pages = append(*pages, page)
		pageCount := (total + limit - 1) / limit
		w.Header().Set("X-Pagination-Page", strconv.Itoa(page))
		w.Header().Set("X-Pagination-Page-Count", strconv.Itoa(pageCount))
		w.Header().Set("X-Pagination-Item-Count", strconv.Itoa(total))
		var rows []string
		for i := (page-1)*limit + 1; i <= min(page*limit, total); i++ {
			m := fmt.Sprintf(`{"title":"Title %d","year":2020,"ids":{"trakt":%d,"tmdb":%d}}`, i, i, 1000+i)
			if wrapped {
				m = fmt.Sprintf(`{"watchers":%d,"show":%s}`, 500-i, m)
			}
			rows = append(rows, m)
		}
		io.WriteString(w, "["+strings.Join(rows, ",")+"]")
	}))
}

func TestWatchlistPaginates(t *testing.T) {
	var pages []int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		checkHeaders(t, r)
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		pages = append(pages, page)
		var rows []string
		n := 100
		if page == 2 {
			n = 3
		}
		for i := range n {
			rows = append(rows, fmt.Sprintf(`{"type":"movie","movie":{"title":"M","year":2001,"ids":{"trakt":%d}}}`, page*1000+i))
		}
		io.WriteString(w, "["+strings.Join(rows, ",")+"]")
	}))
	defer srv.Close()
	res, err := client(srv.URL).Watchlist(context.Background(), "sean")
	if err != nil || len(res) != 103 || len(pages) != 2 {
		t.Fatalf("watchlist %d entries, pages %v, err %v", len(res), pages, err)
	}
}

func TestPopularLimitAndCap(t *testing.T) {
	var pages []int
	srv := pagedServer(t, "/movies/popular", 5000, false, &pages)
	defer srv.Close()
	c := client(srv.URL)
	res, err := c.Popular(context.Background(), core.KindMovie, 250)
	if err != nil || len(res) != 250 || len(pages) != 3 || res[0].IDs["tmdb"] != "1001" || res[0].Kind != core.KindMovie {
		t.Fatalf("popular %d, pages %v, err %v", len(res), pages, err)
	}
	pages = nil
	res, err = c.Popular(context.Background(), core.KindMovie, 100000)
	if err != nil || len(res) != pageSize*maxPages || len(pages) != maxPages {
		t.Fatalf("cap: %d entries, %d pages, err %v", len(res), len(pages), err)
	}
}

func TestTrendingUnwrapsShows(t *testing.T) {
	var pages []int
	srv := pagedServer(t, "/shows/trending", 30, true, &pages)
	defer srv.Close()
	res, err := client(srv.URL).Trending(context.Background(), core.KindTV, 10)
	if err != nil || len(res) != 10 || len(pages) != 1 || res[0].Kind != core.KindTV || res[0].Title != "Title 1" || res[0].IDs["trakt"] != "1" {
		t.Fatalf("trending %+v pages %v err %v", res, pages, err)
	}
}

func TestNotConfigured(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls++ }))
	defer srv.Close()
	c := New(srv.URL, nil, func(string) string { return "" })
	if _, err := c.List(context.Background(), "u", "l"); !errors.Is(err, metadata.ErrNotConfigured) {
		t.Fatalf("list err %v", err)
	}
	if _, err := c.Trending(context.Background(), core.KindMovie, 10); !errors.Is(err, metadata.ErrNotConfigured) || calls != 0 {
		t.Fatalf("trending err %v calls %d", err, calls)
	}
}
