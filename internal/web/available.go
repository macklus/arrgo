package web

import (
	"context"
	"net/http"
	"sort"
	"strings"

	"github.com/labstack/echo/v5"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/kit/textnorm"
	"github.com/macklus/arrgo/internal/media/tv"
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
