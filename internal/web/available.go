package web

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/labstack/echo/v5"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/kit/textnorm"
	"github.com/macklus/arrgo/internal/media/tv"
	"github.com/macklus/arrgo/internal/search"
	"github.com/macklus/arrgo/internal/store"
	"github.com/macklus/arrgo/internal/web/views"
)

const availablePageSize = 100

// availableFilter reads the filters of the Available page from the query.
func availableFilter(c *echo.Context) views.AvailableFilter {
	f := views.AvailableFilter{SourceID: queryInt(c, "source", 0), Kind: c.QueryParam("kind"),
		Query: strings.TrimSpace(c.QueryParam("q")), Page: max(int(queryInt(c, "page", 1)), 1),
		Quality: c.QueryParam("quality"), Codec: c.QueryParam("codec"), Audio: c.QueryParam("audio"),
		Lang: c.QueryParam("lang"), Subs: c.QueryParam("subs"), Identified: c.QueryParam("identified"), Library: c.QueryParam("library")}
	if f.Identified != "yes" && f.Identified != "no" {
		f.Identified = ""
	}
	if f.Library != "yes" && f.Library != "no" {
		f.Library = ""
	}
	switch core.MediaKind(f.Kind) {
	case core.KindMovie, core.KindTV, core.KindMusic, core.KindBook, core.KindGame:
	default:
		f.Kind = ""
	}
	return f
}

// itemFilter is the index query of the page filters.
func itemFilter(f views.AvailableFilter, lib libraryIndex) store.ItemFilter {
	return store.ItemFilter{SourceID: f.SourceID, Kind: core.MediaKind(f.Kind), Text: f.Query,
		Quality: f.Quality, Codec: f.Codec, Audio: f.Audio, Lang: f.Lang, Subs: f.Subs, Identified: f.Identified,
		InLibrary: f.Library, Library: lib.keys}
}

// libraryIndex finds the library title a release was identified as.
type libraryIndex struct {
	keys  []string               // store.LibraryKey of every provider id of every title
	byKey map[string]core.Entity // the title of each key
}

func (s *Server) libraryIndex(ctx context.Context) libraryIndex {
	l := libraryIndex{byKey: map[string]core.Entity{}}
	ents, err := s.App.Entities(ctx, store.EntityFilter{ParentID: -1})
	if err != nil {
		return l
	}
	for _, e := range ents {
		for p, id := range e.IDs {
			if id == "" {
				continue
			}
			k := store.LibraryKey(e.Kind, p, id)
			if _, dup := l.byKey[k]; !dup {
				l.byKey[k] = e
				l.keys = append(l.keys, k)
			}
		}
	}
	sort.Strings(l.keys)
	return l
}

// entityOf is the library title of an identification.
func (l libraryIndex) entityOf(id *store.Ident) (core.Entity, bool) {
	if id == nil || id.Status != store.IdentMatched {
		return core.Entity{}, false
	}
	if p, v, ok := strings.Cut(id.Key, ":"); ok {
		if e, ok := l.byKey[store.LibraryKey(id.Kind, p, v)]; ok {
			return e, true
		}
	}
	for p, v := range id.IDs {
		if e, ok := l.byKey[store.LibraryKey(id.Kind, p, v)]; ok {
			return e, true
		}
	}
	return core.Entity{}, false
}

// availableBase gathers what every Available view needs: the sources, their counts and
// the facets.
func (s *Server) availableBase(ctx context.Context, f views.AvailableFilter) (views.Available, map[int64]string, error) {
	v := views.Available{Filter: f, PageSize: availablePageSize}
	comps, _ := s.App.Components(ctx, store.TableSources)
	var counts map[int64]int
	if s.B != nil && s.B.Index.DB != nil {
		counts = s.B.Index.CountBySource(ctx)
	}
	names := map[int64]string{}
	for _, cp := range comps {
		names[cp.ID] = cp.Name
		v.Sources = append(v.Sources, views.AvailableSource{ID: cp.ID, Name: cp.Name, Type: cp.Type, Count: counts[cp.ID]})
		v.Total += counts[cp.ID]
	}
	sort.SliceStable(v.Sources, func(i, j int) bool { return strings.ToLower(v.Sources[i].Name) < strings.ToLower(v.Sources[j].Name) })
	return v, names, nil
}

// availablePage lists what the sources have indexed: a line per series (its releases open
// under it) and per other release. Every column header is a filter.
func (s *Server) availablePage(c *echo.Context) error {
	ctx := c.Request().Context()
	f := availableFilter(c)
	v, names, _ := s.availableBase(ctx, f)
	if s.B == nil || s.B.Index.DB == nil {
		return render(c, http.StatusOK, views.AvailablePage(s.page(c, "Available"), v))
	}
	facets, err := s.B.Index.Facets(ctx)
	if err != nil {
		return err
	}
	v.Facets = facets
	lib := s.libraryIndex(ctx)
	q := itemFilter(f, lib)
	q.Limit, q.Offset = availablePageSize, (f.Page-1)*availablePageSize
	groups, err := s.B.Index.BrowseGroups(ctx, q)
	if err != nil {
		return err
	}
	items := make([]store.IndexedItem, 0, len(groups))
	for _, g := range groups {
		items = append(items, g.Latest)
	}
	rows, err := s.availableRows(ctx, items, names, lib)
	if err != nil {
		return err
	}
	for i, g := range groups {
		if !strings.HasPrefix(g.Key, "i:") && g.Count > 1 { // a series with one release is that release
			rows[i].Group = &views.AvailableGroup{Key: g.Key, Count: g.Count, Episodes: g.Episodes}
			if rows[i].Lib != "" {
				rows[i].Lib = "lib"
			}
		}
	}
	v.Rows = rows
	v.Idents, _ = s.B.Index.IdentStats(ctx)
	return render(c, http.StatusOK, views.AvailablePage(s.page(c, "Available"), v))
}

// availableGroup lists the releases of one series, opened under its line.
func (s *Server) availableGroup(c *echo.Context) error {
	ctx := c.Request().Context()
	key := c.QueryParam("key")
	if key == "" || s.B == nil || s.B.Index.DB == nil {
		return echo.NewHTTPError(http.StatusBadRequest, "no group")
	}
	f := availableFilter(c)
	v, names, _ := s.availableBase(ctx, f)
	lib := s.libraryIndex(ctx)
	items, err := s.B.Index.GroupItems(ctx, itemFilter(f, lib), key, availablePageSize)
	if err != nil {
		return err
	}
	if v.Rows, err = s.availableRows(ctx, items, names, lib); err != nil {
		return err
	}
	return render(c, http.StatusOK, views.AvailableGroupRows(s.page(c, "Available"), v))
}

// availableRows are the lines of releases: the episode they carry, what they were identified
// as, and whether the library has them.
func (s *Server) availableRows(ctx context.Context, items []store.IndexedItem, names map[int64]string, lib libraryIndex) ([]views.AvailableRow, error) {
	episodes := s.episodeTitles(ctx, items)
	subjects := make([]string, 0, len(items))
	for _, it := range items {
		subjects = append(subjects, it.Subject)
	}
	idents, err := s.B.Index.Idents(ctx, subjects)
	if err != nil {
		return nil, err
	}
	rows := make([]views.AvailableRow, 0, len(items))
	for _, it := range items {
		row := views.AvailableRow{IndexedItem: it, Source: names[it.SourceID], Episode: episodes[it.ID]}
		if id, ok := idents[it.Subject]; ok {
			row.Ident = &id
		}
		rows = append(rows, row)
	}
	s.markLibrary(ctx, rows, lib)
	s.nameRows(ctx, rows, lib)
	return rows, nil
}

// localTitleBudget is how long a page waits for the translations of the titles it shows
// (TMDB, cached a week): the ones that take longer are shown in English this time and are
// translated for the next.
const localTitleBudget = 2 * time.Second

// nameRows sets how each identified release is shown: its title in the library language
// (the library's own name when it has the title, else TMDB's translation, else the
// provider's title), the page it opens in arrgo (the title's page in the library, else its
// add page, as the *arr apps open a series before adding it) and its poster.
func (s *Server) nameRows(ctx context.Context, rows []views.AvailableRow, lib libraryIndex) {
	type want struct {
		kind core.MediaKind
		id   string
	}
	var todo []want
	seen := map[want]bool{}
	for i := range rows {
		r := &rows[i]
		if r.Episode == "" && r.Parsed.Kind == core.KindTV {
			r.Episode = tv.EpisodeName(r.Title)
		}
		if r.Ident == nil || r.Ident.Status != store.IdentMatched {
			continue
		}
		id := r.Ident
		r.Name, r.Poster = id.Title, id.Poster
		if e, ok := lib.entityOf(id); ok {
			r.Name, r.NameURL = views.DisplayTitle(e), entityURL(e)
			if p := e.ImageRefs["poster"]; p != "" {
				r.Poster = p
			}
			continue
		}
		if path, ok := kindPaths[id.Kind]; ok && id.Key != "" {
			r.NameURL = "/" + path + "/add?q=" + url.QueryEscape(id.Title) + "&key=" + url.QueryEscape(id.Key)
		}
		if w := (want{id.Kind, tmdbIDOf(id)}); w.id != "" && (w.kind == core.KindMovie || w.kind == core.KindTV) && !seen[w] {
			seen[w] = true
			todo = append(todo, w)
		}
	}
	lang := views.LibraryLanguage()
	if prefix, _, _ := strings.Cut(lang, "-"); lang == "" || strings.EqualFold(prefix, "en") || len(todo) == 0 ||
		s.B == nil || s.B.LocalTitle == nil {
		return
	}
	// Asked in parallel, a few at a time; the page waits localTitleBudget at most, the rest
	// goes on in the background so it is in TMDB's cache next time.
	var mu sync.Mutex
	titles := map[want]string{}
	jobs := make(chan want)
	bg := context.WithoutCancel(ctx)
	go func() {
		defer close(jobs)
		for _, w := range todo {
			jobs <- w
		}
	}()
	var wg sync.WaitGroup
	for range min(8, len(todo)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for w := range jobs {
				wctx, cancel := context.WithTimeout(bg, 20*time.Second)
				t, err := s.B.LocalTitle(wctx, w.kind, w.id)
				cancel()
				if err == nil && t != "" {
					mu.Lock()
					titles[w] = t
					mu.Unlock()
				}
			}
		}()
	}
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(localTitleBudget):
	case <-ctx.Done():
	}
	mu.Lock()
	defer mu.Unlock()
	for i := range rows {
		r := &rows[i]
		if r.Ident == nil || r.Lib != "" { // the library's own name is already there
			continue
		}
		if t := titles[want{r.Ident.Kind, tmdbIDOf(r.Ident)}]; t != "" {
			r.Name = t
		}
	}
}

// tmdbIDOf is the TMDB id of an identification ("" = none known).
func tmdbIDOf(id *store.Ident) string {
	if p, v, ok := strings.Cut(id.Key, ":"); ok && p == "tmdb" {
		return v
	}
	return id.IDs["tmdb"]
}

// markLibrary sets what the library has of each release: the file of a movie (or album,
// book, game), the episodes of a series.
func (s *Server) markLibrary(ctx context.Context, rows []views.AvailableRow, lib libraryIndex) {
	type show struct {
		series core.Entity
		eps    []core.Entity
	}
	shows := map[int64]*show{}
	var ids []int64
	for i := range rows {
		e, ok := lib.entityOf(rows[i].Ident)
		if !ok {
			continue
		}
		rows[i].Lib = "lib"
		if e.Kind != core.KindTV {
			ids = append(ids, e.ID)
			continue
		}
		if _, ok := shows[e.ID]; !ok {
			eps, _ := s.App.Entities(ctx, store.EntityFilter{ParentID: e.ID})
			shows[e.ID] = &show{series: e, eps: eps}
			for _, ep := range eps {
				ids = append(ids, ep.ID)
			}
		}
	}
	if len(ids) == 0 {
		return
	}
	files, err := s.App.WithFiles(ctx, ids)
	if err != nil {
		return
	}
	for i := range rows {
		e, ok := lib.entityOf(rows[i].Ident)
		if !ok {
			continue
		}
		if e.Kind != core.KindTV {
			rows[i].Lib = ifText(files[e.ID], "have", "wanted")
			continue
		}
		// An episode (or a season pack) is there when every episode it carries has its file.
		sh, covered, all := shows[e.ID], 0, true
		for _, ep := range sh.eps {
			if tv.Covers(sh.series.Extra["series_type"], ep, rows[i].Parsed) {
				covered++
				all = all && files[ep.ID]
			}
		}
		rows[i].Lib = ifText(covered > 0 && all, "have", "missing")
	}
}

// episodeTitles finds, for episode releases of series in the library, the title of the
// episode they carry (by item id).
func (s *Server) episodeTitles(ctx context.Context, items []store.IndexedItem) map[int64]string {
	norms := map[string]bool{}
	for _, it := range items {
		if it.Parsed.Kind == core.KindTV && it.Parsed.Title != "" && !it.Parsed.FullSeason {
			norms[textnorm.Title(it.Parsed.Title)] = true
		}
	}
	out := map[int64]string{}
	if len(norms) == 0 {
		return out
	}
	list := make([]string, 0, len(norms))
	for n := range norms {
		list = append(list, n)
	}
	series, err := s.App.Entities(ctx, store.EntityFilter{Kind: core.KindTV, ParentID: -1, TitleNorm: list})
	if err != nil {
		return out
	}
	type show struct {
		entity core.Entity
		eps    []core.Entity
	}
	byNorm := map[string]*show{}
	for _, sr := range series {
		n := textnorm.Title(sr.Title)
		if _, dup := byNorm[n]; dup {
			continue
		}
		eps, _ := s.App.Entities(ctx, store.EntityFilter{ParentID: sr.ID})
		byNorm[n] = &show{entity: sr, eps: eps}
	}
	for _, it := range items {
		sh := byNorm[textnorm.Title(it.Parsed.Title)]
		if sh == nil || it.Parsed.Kind != core.KindTV {
			continue
		}
		for _, ep := range sh.eps {
			if ep.Title != "" && tv.Covers(sh.entity.Extra["series_type"], ep, it.Parsed) {
				out[it.ID] = ep.Title
				break
			}
		}
	}
	return out
}

// availableItem loads an indexed release and what it was identified as.
func (s *Server) availableItem(c *echo.Context) (store.IndexedItem, store.Ident, error) {
	ctx := c.Request().Context()
	it, err := s.B.Index.Item(ctx, paramInt(c, "id"))
	if err != nil {
		return it, store.Ident{}, err
	}
	idents, err := s.B.Index.Idents(ctx, []string{it.Subject})
	if err != nil {
		return it, store.Ident{}, err
	}
	id, ok := idents[it.Subject]
	if !ok || id.Status != store.IdentMatched || id.Key == "" {
		return it, id, errors.New("this release is not identified yet: search its title instead")
	}
	return it, id, nil
}

// identEntity is what a release was identified as, with every provider id known for it.
func identEntity(id store.Ident) core.Entity {
	e := core.Entity{Kind: id.Kind, Title: id.Title, Year: id.Year, IDs: map[string]string{}}
	for p, v := range id.IDs {
		e.IDs[p] = v
	}
	if p, v, ok := strings.Cut(id.Key, ":"); ok {
		e.IDs[p] = v
	}
	return e
}

// availableBack is the Available page the action came from.
func availableBack(c *echo.Context) string {
	if b := c.FormValue("back"); strings.HasPrefix(b, "/available") {
		return b
	}
	return "/available"
}

// availableDownload downloads one indexed release: its title is added to the library when it
// is not there (a series without monitoring the rest of it), and this very release is sent
// to the download client, for the episode or season it holds.
func (s *Server) availableDownload(c *echo.Context) error {
	ctx := c.Request().Context()
	back := availableBack(c)
	it, id, err := s.availableItem(c)
	if err != nil {
		return s.redirect(c, back, err.Error())
	}
	lib, ok := search.InLibrary(ctx, s.App, identEntity(id))
	if !ok {
		monitor := "none" // a series: only what is downloaded from here
		if _, eid, err := s.addToLibrary(c, id.Kind, id.Key, it.Parsed.Platform, monitor, false); err != nil {
			return s.redirect(c, back, err.Error())
		} else if lib, err = s.App.Entity(ctx, eid); err != nil {
			return err
		}
	}
	target := lib
	if lib.Kind == core.KindTV {
		if target, err = s.episodeOf(ctx, lib, it.Parsed); err != nil {
			return s.redirect(c, entityURL(lib), err.Error())
		}
	}
	if err := s.B.Engine.GrabItem(ctx, target.ID, it.ID); err != nil {
		return s.redirect(c, entityURL(lib), "Download failed: "+err.Error())
	}
	return s.redirect(c, entityURL(lib), it.Title+": sent to the download client.")
}

// episodeOf is the episode of a series a release holds: its episode, or the first episode of
// the season for a season pack (the pack's other episodes are placed with it).
func (s *Server) episodeOf(ctx context.Context, series core.Entity, p core.Parsed) (core.Entity, error) {
	if p.Season == 0 {
		return core.Entity{}, errors.New("the release does not say which season it holds: use the series' interactive search")
	}
	eps, err := s.App.Entities(ctx, store.EntityFilter{ParentID: series.ID, Season: p.Season})
	if err != nil {
		return core.Entity{}, err
	}
	var first *core.Entity
	for i := range eps {
		ep := &eps[i]
		if ep.Season != p.Season {
			continue
		}
		if !p.FullSeason && p.Episode > 0 && ep.Episode == p.Episode {
			return *ep, nil
		}
		if first == nil || ep.Episode < first.Episode {
			first = ep
		}
	}
	if (p.FullSeason || p.Episode == 0) && first != nil {
		return *first, nil
	}
	return core.Entity{}, fmt.Errorf("season %d episode %d is not in the series' episode list yet", p.Season, p.Episode)
}

// availableSeries marks a whole series for download: added with every season monitored, or,
// already in the library, every episode monitored; then everything missing is searched.
func (s *Server) availableSeries(c *echo.Context) error {
	ctx := c.Request().Context()
	back := availableBack(c)
	_, id, err := s.availableItem(c)
	if err != nil {
		return s.redirect(c, back, err.Error())
	}
	if id.Kind != core.KindTV {
		return s.redirect(c, back, "This release is not a series.")
	}
	lib, ok := search.InLibrary(ctx, s.App, identEntity(id))
	if !ok {
		ent, eid, err := s.addToLibrary(c, core.KindTV, id.Key, "", "all", true)
		if err != nil {
			return s.redirect(c, back, err.Error())
		}
		return s.redirect(c, fmt.Sprintf("/%s/%d", kindPaths[core.KindTV], eid), views.EntityTitle(ent)+" added with every season: what the sources have is being downloaded, the rest as it shows up.")
	}
	_ = s.App.SetMonitored(ctx, lib.ID, true)
	eps, _ := s.App.Entities(ctx, store.EntityFilter{ParentID: lib.ID})
	for _, ep := range eps {
		if ep.Season > 0 && !ep.Monitored {
			_ = s.App.SetMonitored(ctx, ep.ID, true)
		}
	}
	if err := s.B.Engine.EnsureJobs(ctx, lib.ID); err != nil {
		return err
	}
	go func() {
		if err := s.B.Engine.SearchEntity(context.WithoutCancel(ctx), lib.ID, true); err != nil {
			s.Log.Warn("whole series search", "entity_id", lib.ID, "err", err)
		}
	}()
	return s.redirect(c, entityURL(lib), views.EntityTitle(lib)+": every season monitored; searching what is missing.")
}
