package web

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/labstack/echo/v5"

	"github.com/macklus/arrgo/internal/catalog/metadb"
	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/kit/textnorm"
	"github.com/macklus/arrgo/internal/media"
	"github.com/macklus/arrgo/internal/media/platform"
	"github.com/macklus/arrgo/internal/search"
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

// searchLive is the dropdown under the header search box (htmx). It answers at once with one
// group per kind; each group asks for its own results (searchGroup), so the kinds whose
// providers answer first are shown first instead of all waiting for the slowest one.
func (s *Server) searchLive(c *echo.Context) error {
	d := views.SearchData{Query: strings.TrimSpace(c.QueryParam("q")), Kind: c.QueryParam("kind")}
	if d.Query == "" {
		return c.NoContent(http.StatusOK)
	}
	var inLibrary map[core.MediaKind]bool
	for _, k := range searchKinds {
		if d.Kind != "" && string(k) != d.Kind {
			continue
		}
		if !s.available(k) && !s.metadataFor(k) {
			if inLibrary == nil { // kinds not set up still show what the library has of them
				inLibrary = map[core.MediaKind]bool{}
				ents, _ := s.App.Entities(c.Request().Context(), store.EntityFilter{ParentID: -1, Search: d.Query, Limit: 100})
				for _, e := range ents {
					inLibrary[e.Kind] = true
				}
			}
			if !inLibrary[k] {
				continue
			}
		}
		d.Groups = append(d.Groups, string(k))
	}
	return render(c, http.StatusOK, views.SearchDropdown(d))
}

// searchGroup is the results of one kind in the dropdown under the search box (htmx).
func (s *Server) searchGroup(c *echo.Context) error {
	if !core.MediaKind(c.QueryParam("kind")).Valid() {
		return echo.NewHTTPError(http.StatusBadRequest, "unknown kind")
	}
	perKind := 5
	if c.QueryParam("only") == "1" { // the kind's tab: a longer list
		perKind = 10
	}
	return render(c, http.StatusOK, views.SearchGroupRows(s.searchData(c, perKind)))
}

// searchData resolves the query in the content databases of every kind (or of the kind asked
// for) and tells, for each title, whether it is in the library, downloading, available in the
// sources or nowhere yet. Library items matching the query by title but unknown to the
// providers are listed too.
func (s *Server) searchData(c *echo.Context, perKind int) views.SearchData {
	ctx := c.Request().Context()
	u := currentUser(c)
	d := views.SearchData{Query: strings.TrimSpace(c.QueryParam("q")), Kind: c.QueryParam("kind"), CSRF: csrfToken(c)}
	if d.Query == "" {
		return d
	}
	found := s.lookupAll(ctx, d)
	listed := map[int64]bool{}
	perKindCount := map[core.MediaKind]int{}
	for _, k := range searchKinds {
		for _, e := range found.results[k] {
			if perKindCount[k] >= perKind {
				break
			}
			key := lookupKey(e)
			if key == "" {
				continue
			}
			if lib, ok := search.InLibrary(ctx, s.App, e); ok {
				if listed[lib.ID] {
					continue
				}
				listed[lib.ID] = true
				d.Results = append(d.Results, s.libraryHit(ctx, lib))
			} else {
				d.Results = append(d.Results, s.newHit(ctx, u, e, key))
			}
			perKindCount[k]++
		}
	}
	// Library items the providers did not return (added by hand, other titles).
	ents, _ := s.App.Entities(ctx, store.EntityFilter{ParentID: -1, Search: d.Query, Limit: 100})
	for _, e := range ents {
		if listed[e.ID] || d.Kind != "" && string(e.Kind) != d.Kind || perKindCount[e.Kind] >= perKind {
			continue
		}
		listed[e.ID] = true
		perKindCount[e.Kind]++
		d.Results = append(d.Results, s.libraryHit(ctx, e))
	}
	d.Errors = found.errors
	return d
}

type lookups struct {
	results map[core.MediaKind][]core.Entity
	errors  []string
}

// lookupAll asks the content databases of every kind in parallel.
func (s *Server) lookupAll(ctx context.Context, d views.SearchData) lookups {
	out := lookups{results: map[core.MediaKind][]core.Entity{}}
	if s.B == nil || s.B.Meta == nil {
		return out
	}
	lctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, k := range searchKinds {
		if d.Kind != "" && string(k) != d.Kind || !s.available(k) || !s.metadataFor(k) {
			continue
		}
		wg.Add(1)
		go func(k core.MediaKind) {
			defer wg.Done()
			res, err := s.lookupContent(lctx, core.Query{Kind: k, Text: d.Query})
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				out.errors = append(out.errors, kindName(k)+" providers did not answer in time; results may be incomplete.")
				s.Log.Debug("search lookup", "kind", k, "err", err)
			}
			out.results[k] = res
		}(k)
	}
	wg.Wait()
	return out
}

// libraryHit describes a library item: have it, downloading or wanted.
func (s *Server) libraryHit(ctx context.Context, e core.Entity) views.SearchHit {
	r := s.entityRow(ctx, e)
	h := views.SearchHit{Kind: string(e.Kind), Title: searchTitle(e), Meta: searchMeta(e), Image: e.ImageRefs["poster"],
		URL: r.URL, Status: r.Status}
	switch {
	case r.HasFile:
		h.State, h.Detail = string(search.Have), r.Quality
	case r.Status != "missing" && r.Status != "unmonitored" && !strings.Contains(r.Status, " of "):
		h.State = string(search.Downloading)
	default:
		h.State = string(search.Wanted)
	}
	return h
}

// newHit describes a title not in the library: available in the sources or not, with the
// action the user may take (download or want it; request it for users).
func (s *Server) newHit(ctx context.Context, u store.User, e core.Entity, key string) views.SearchHit {
	h := views.SearchHit{Kind: string(e.Kind), Title: searchTitle(e), Meta: searchMeta(e), Image: e.ImageRefs["poster"],
		Key: key, Year: e.Year, Artist: e.Extra["artist"], Author: e.Extra["author"], Platform: e.Extra["platform"],
		State: string(search.Missing)}
	if s.B.Index.DB != nil {
		if a := (search.Finder{Index: s.B.Index, Kinds: s.B.Kinds}).Available(ctx, e); a.Releases > 0 {
			h.State, h.Releases, h.Sources, h.Detail = string(search.Available), a.Releases, a.Sources, a.Best
		}
	}
	switch {
	case u.Role == "admin" && (e.Kind != core.KindGame || h.Platform != ""):
		h.Action = "add"
	case u.Role == "admin": // a game needs its platform: chosen on the add page
		h.AddURL = "/" + kindPaths[e.Kind] + "/add?q=" + url.QueryEscape(addQuery(e)) + "&key=" + url.QueryEscape(key)
	case u.Role == "user":
		h.Action = "request"
	}
	return h
}

// searchAdd adds a search result to the library, monitored, and searches it at once: what
// the sources have is downloaded now, anything else as soon as it shows up.
func (s *Server) searchAdd(c *echo.Context) error {
	k := core.MediaKind(c.FormValue("kind"))
	if !k.Valid() {
		return echo.NewHTTPError(http.StatusBadRequest, "unknown kind")
	}
	back := "/search?q=" + url.QueryEscape(c.FormValue("q"))
	ent, id, err := s.addToLibrary(c, k, strings.TrimSpace(c.FormValue("key")), c.FormValue("platform"), "all", true)
	if err != nil {
		return s.redirect(c, back, err.Error())
	}
	msg := views.EntityTitle(ent) + " added: it is downloaded as soon as a source has it."
	if c.FormValue("available") == "true" {
		msg = views.EntityTitle(ent) + " added: downloading the best release."
	}
	return s.redirect(c, fmt.Sprintf("/%s/%d", kindPaths[k], id), msg)
}

// addToLibrary adds a title of the content databases to the library by its provider key,
// monitored, in the kind's first root folder. A series is monitored as monitor says ("all",
// "none"...); a game needs its platform. With search, what the sources have is searched now.
func (s *Server) addToLibrary(c *echo.Context, k core.MediaKind, key, plat, monitor string, search bool) (core.Entity, int64, error) {
	ctx := c.Request().Context()
	ent, err := s.lookupEntity(ctx, k, key)
	if err != nil {
		return ent, 0, err
	}
	if ent.Extra == nil {
		ent.Extra = map[string]string{}
	}
	if k == core.KindGame {
		pl, ok := platform.BySlug(plat)
		if !ok {
			return ent, 0, errors.New("choose the game's platform on its add page")
		}
		ent.Extra["platform"] = pl.Slug
	}
	ent.Monitored = true
	if k == core.KindTV {
		ent.Extra["monitor"] = monitor
		applyMonitorOption(&ent, monitor)
	}
	roots, _ := s.App.RootFolders(ctx, k)
	if len(roots) == 0 {
		return ent, 0, fmt.Errorf("add a root folder for %s first (Settings → Root folders)", kindName(k))
	}
	ent.RootID = roots[0].ID
	id, err := s.B.Engine.Add(ctx, ent, search)
	if err != nil {
		return ent, 0, fmt.Errorf("cannot add: %w", err)
	}
	s.Log.Info("added", "kind", k, "title", ent.Title, "entity_id", id, "by", currentUser(c).Username)
	return ent, id, nil
}

// metadataFor reports whether titles of kind can be looked up.
func (s *Server) metadataFor(k core.MediaKind) bool {
	if s.B == nil || s.B.Meta == nil || !s.B.Meta.Available(k) {
		return false
	}
	return s.B.MetadataFor == nil || s.B.MetadataFor(k)
}

func kindName(k core.MediaKind) string {
	return map[core.MediaKind]string{core.KindMovie: "Movie", core.KindTV: "Series", core.KindMusic: "Album", core.KindBook: "Book", core.KindGame: "Game"}[k]
}

// searchTitle is a result's title in the library language when the provider has it.
func searchTitle(e core.Entity) string { return media.NameTitle(e) }

// lookupContent asks the content databases for q in the library language (English when a
// title has no translation) and puts the best matches first. A year at the end of the text
// ("alien 1979") is taken as the year.
func (s *Server) lookupContent(ctx context.Context, q core.Query) ([]core.Entity, error) {
	if q.Year == 0 && !strings.Contains(q.Text, ":") {
		if y := yearSuffix(q.Text); y > 0 {
			q.Year, q.Text = y, strings.TrimSpace(q.Text[:len(q.Text)-4])
		}
	}
	q.Language = s.App.Setting(ctx, SettingLanguage, "")
	res, err := s.B.Meta.Lookup(ctx, q)
	for i := range res {
		e := &res[i]
		if t := e.Extra["local_title"]; t != "" && sameLanguage(e.Extra["local_language"], q.Language) {
			e.Extra["name_title"] = t // shown, and EntityTitle; Title stays the provider's
		}
	}
	if !strings.Contains(q.Text, ":") {
		norm := textnorm.Title(q.Text)
		scores := make([]int, len(res))
		for i, e := range res {
			scores[i] = metadb.EntityMatch(norm, q.Year, e)
		}
		idx := make([]int, len(res))
		for i := range idx {
			idx[i] = i
		}
		// Providers already order by relevance and popularity: that order breaks the ties.
		sort.SliceStable(idx, func(a, b int) bool { return scores[idx[a]] > scores[idx[b]] })
		sorted := make([]core.Entity, len(res))
		for i, j := range idx {
			sorted[i] = res[j]
		}
		res = sorted
	}
	return res, err
}

// sameLanguage compares two TMDB language codes by their language ("es-ES" and "es-MX").
func sameLanguage(a, b string) bool {
	pa, _, _ := strings.Cut(a, "-")
	pb, _, _ := strings.Cut(b, "-")
	return pa != "" && strings.EqualFold(pa, pb)
}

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
