package web

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/labstack/echo/v5"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/store"
	"github.com/macklus/arrgo/internal/web/views"
)

var searchKinds = []core.MediaKind{core.KindMovie, core.KindTV, core.KindMusic, core.KindBook, core.KindGame}

// search is the results page of the header search box.
func (s *Server) search(c *echo.Context) error {
	d := s.searchData(c, 30)
	p := s.page(c, "Search")
	if d.Query != "" {
		p.Title = "Results for “" + d.Query + "”"
	}
	return render(c, http.StatusOK, views.SearchPage(p, d))
}

// searchLive is the dropdown under the header search box (htmx).
func (s *Server) searchLive(c *echo.Context) error {
	d := s.searchData(c, 5)
	if d.Query == "" {
		return c.NoContent(http.StatusOK)
	}
	return render(c, http.StatusOK, views.SearchDropdown(d))
}

// searchData finds the query in the library and in the metadata providers of every kind
// (or of the kind asked for).
func (s *Server) searchData(c *echo.Context, perKind int) views.SearchData {
	ctx := c.Request().Context()
	u := currentUser(c)
	d := views.SearchData{Query: strings.TrimSpace(c.QueryParam("q")), Kind: c.QueryParam("kind"), Counts: map[string]int{}}
	if d.Query == "" {
		return d
	}
	kinds := []core.MediaKind{}
	for _, k := range searchKinds {
		if s.available(k) {
			kinds = append(kinds, k)
		}
	}
	// The library first: what the user already has.
	have := map[string]bool{}
	ents, _ := s.App.Entities(ctx, store.EntityFilter{ParentID: -1, Search: d.Query, Limit: 200})
	for _, e := range ents {
		for prov, id := range e.IDs {
			have[string(e.Kind)+"|"+prov+":"+id] = true
		}
		d.Counts[string(e.Kind)]++
		if d.Kind != "" && string(e.Kind) != d.Kind || d.CountLibrary(e.Kind) >= perKind {
			continue
		}
		r := s.entityRow(ctx, e)
		d.Library = append(d.Library, views.SearchHit{Kind: string(e.Kind), Title: searchTitle(e), Meta: searchMeta(e),
			URL: r.URL, Image: e.ImageRefs["poster"], Status: r.Status})
	}
	// Then what can be added, from every provider in parallel.
	if s.B != nil && s.B.Meta != nil {
		lctx, cancel := context.WithTimeout(ctx, 8*time.Second)
		defer cancel()
		var mu sync.Mutex
		var wg sync.WaitGroup
		found := map[core.MediaKind][]core.Entity{}
		for _, k := range kinds {
			if d.Kind != "" && string(k) != d.Kind || !s.B.Meta.Available(k) {
				continue
			}
			if (k == core.KindMovie || k == core.KindTV) && s.B.TMDBConfigured != nil && !s.B.TMDBConfigured() {
				continue
			}
			wg.Add(1)
			go func(k core.MediaKind) {
				defer wg.Done()
				res, err := s.B.Meta.Lookup(lctx, core.Query{Kind: k, Text: d.Query})
				mu.Lock()
				defer mu.Unlock()
				if err != nil {
					d.Errors = append(d.Errors, kindName(k)+": "+err.Error())
				}
				found[k] = res
			}(k)
		}
		wg.Wait()
		for _, k := range kinds {
			n := 0
			for _, e := range found[k] {
				key := lookupKey(e)
				if key == "" || have[string(k)+"|"+key] {
					continue
				}
				n++
				if n > perKind {
					continue
				}
				h := views.SearchHit{Kind: string(k), Title: searchTitle(e), Meta: searchMeta(e), Image: e.ImageRefs["poster"]}
				switch {
				case u.Role == "admin":
					h.AddURL = "/" + kindPaths[k] + "/add?q=" + url.QueryEscape(addQuery(e)) + "&key=" + url.QueryEscape(key)
					h.AddLabel = "Add"
				case u.Role == "user":
					h.AddURL = "/requests/new?kind=" + string(k) + "&q=" + url.QueryEscape(addQuery(e))
					h.AddLabel = "Request"
				}
				d.New = append(d.New, h)
			}
			d.NewCounts += min(n, perKind)
		}
	}
	return d
}

func kindName(k core.MediaKind) string {
	return map[core.MediaKind]string{core.KindMovie: "Movie", core.KindTV: "Series", core.KindMusic: "Album", core.KindBook: "Book", core.KindGame: "Game"}[k]
}

func searchTitle(e core.Entity) string { return e.Title }

// searchMeta is the small line under a result: kind, year and artist or author.
func searchMeta(e core.Entity) string {
	parts := []string{kindName(e.Kind)}
	if e.Year > 0 {
		parts = append(parts, strconv.Itoa(e.Year))
	}
	if a := e.Extra["artist"]; a != "" {
		parts = append(parts, a)
	}
	if a := e.Extra["author"]; a != "" {
		parts = append(parts, a)
	}
	return strings.Join(parts, " · ")
}

// addQuery is what the add page searches to show the chosen result again.
func addQuery(e core.Entity) string {
	who := e.Extra["artist"]
	if who == "" {
		who = e.Extra["author"]
	}
	if who != "" {
		return who + " - " + e.Title
	}
	return e.Title
}
