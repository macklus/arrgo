package web

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"

	"github.com/labstack/echo/v5"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/kit/textnorm"
	"github.com/macklus/arrgo/internal/media/tv"
	"github.com/macklus/arrgo/internal/search"
	"github.com/macklus/arrgo/internal/store"
	"github.com/macklus/arrgo/internal/web/views"
)

const availablePageSize = 100

// availablePage lists what the sources have indexed. Every column header is a filter.
func (s *Server) availablePage(c *echo.Context) error {
	ctx := c.Request().Context()
	f := views.AvailableFilter{SourceID: queryInt(c, "source", 0), Kind: c.QueryParam("kind"),
		Query: strings.TrimSpace(c.QueryParam("q")), Page: max(int(queryInt(c, "page", 1)), 1),
		Quality: c.QueryParam("quality"), Codec: c.QueryParam("codec"), Audio: c.QueryParam("audio"),
		Lang: c.QueryParam("lang"), Subs: c.QueryParam("subs"), Identified: c.QueryParam("identified")}
	if f.Identified != "yes" && f.Identified != "no" {
		f.Identified = ""
	}
	switch core.MediaKind(f.Kind) {
	case core.KindMovie, core.KindTV, core.KindMusic, core.KindBook, core.KindGame:
	default:
		f.Kind = ""
	}
	v := views.Available{Filter: f, PageSize: availablePageSize}
	comps, _ := s.App.Components(ctx, store.TableSources)
	indexed := s.B != nil && s.B.Index.DB != nil
	var counts map[int64]int
	if indexed {
		counts = s.B.Index.CountBySource(ctx)
	}
	names := map[int64]string{}
	for _, cp := range comps {
		names[cp.ID] = cp.Name
		v.Sources = append(v.Sources, views.AvailableSource{ID: cp.ID, Name: cp.Name, Type: cp.Type, Count: counts[cp.ID]})
		v.Total += counts[cp.ID]
	}
	sort.SliceStable(v.Sources, func(i, j int) bool { return strings.ToLower(v.Sources[i].Name) < strings.ToLower(v.Sources[j].Name) })
	if !indexed {
		return render(c, http.StatusOK, views.AvailablePage(s.page(c, "Available"), v))
	}
	facets, err := s.B.Index.Facets(ctx)
	if err != nil {
		return err
	}
	v.Facets = facets
	items, err := s.B.Index.Browse(ctx, store.ItemFilter{SourceID: f.SourceID, Kind: core.MediaKind(f.Kind), Text: f.Query,
		Quality: f.Quality, Codec: f.Codec, Audio: f.Audio, Lang: f.Lang, Subs: f.Subs, Identified: f.Identified,
		Limit: availablePageSize, Offset: (f.Page - 1) * availablePageSize})
	if err != nil {
		return err
	}
	episodes := s.episodeTitles(ctx, items)
	subjects := make([]string, 0, len(items))
	for _, it := range items {
		subjects = append(subjects, it.Subject)
	}
	idents, err := s.B.Index.Idents(ctx, subjects)
	if err != nil {
		return err
	}
	v.Idents, _ = s.B.Index.IdentStats(ctx)
	for _, it := range items {
		row := views.AvailableRow{IndexedItem: it, Source: names[it.SourceID], Episode: episodes[it.ID]}
		if id, ok := idents[it.Subject]; ok {
			row.Ident = &id
		}
		v.Rows = append(v.Rows, row)
	}
	return render(c, http.StatusOK, views.AvailablePage(s.page(c, "Available"), v))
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
