package web

import (
	"net/http"
	"sort"
	"strings"

	"github.com/labstack/echo/v5"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/store"
	"github.com/macklus/arrgo/internal/web/views"
)

const availablePageSize = 100

// availablePage lists what the sources have indexed, filtered by source, kind and title.
func (s *Server) availablePage(c *echo.Context) error {
	ctx := c.Request().Context()
	f := views.AvailableFilter{SourceID: queryInt(c, "source", 0), Kind: c.QueryParam("kind"),
		Query: strings.TrimSpace(c.QueryParam("q")), Page: max(int(queryInt(c, "page", 1)), 1)}
	switch core.MediaKind(f.Kind) {
	case core.KindMovie, core.KindTV, core.KindMusic, core.KindBook:
	default:
		f.Kind = ""
	}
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
	if s.B != nil && s.B.Index.DB != nil {
		items, err := s.B.Index.Browse(ctx, store.ItemFilter{SourceID: f.SourceID, Kind: core.MediaKind(f.Kind), Text: f.Query,
			Limit: availablePageSize, Offset: (f.Page - 1) * availablePageSize})
		if err != nil {
			return err
		}
		for _, it := range items {
			v.Rows = append(v.Rows, views.AvailableRow{IndexedItem: it, Source: names[it.SourceID]})
		}
	}
	return render(c, http.StatusOK, views.AvailablePage(s.page(c, "Available"), v))
}
