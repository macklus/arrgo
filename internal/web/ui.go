package web

import (
	"context"
	"net/http"
	"time"

	"github.com/labstack/echo/v5"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/web/views"
)

// uiRoutes registers the pages every logged-in user can open.
func (s *Server) uiRoutes(g *echo.Group) {
	g.GET("/ui/dashboard", s.dashboard)
	g.GET("/ui/indexing", s.indexing)
}

func (s *Server) dashboard(c *echo.Context) error {
	ctx := c.Request().Context()
	var d views.Dashboard
	d.Users, _ = s.App.CountUsers(ctx)
	ps, _ := s.App.Profiles(ctx)
	d.Profiles = len(ps)
	rs, _ := s.App.RootFolders(ctx, "")
	d.Roots = len(rs)
	d.Movies = s.App.CountEntities(ctx, core.KindMovie)
	d.Series = s.App.CountEntities(ctx, core.KindTV)
	d.Albums = s.App.CountEntities(ctx, core.KindMusic)
	d.Books = s.App.CountEntities(ctx, core.KindBook)
	d.Games = s.App.CountEntities(ctx, core.KindGame)
	wanted, _ := s.App.Jobs(ctx, 0, core.StateWanted)
	d.Wanted = len(wanted)
	d.Queue = len(s.queueRows(ctx))
	if s.B.Health != nil {
		for _, h := range s.B.Health.Problems() {
			d.Health = append(d.Health, views.HealthItem{Name: h.Name, Level: h.Level, Message: h.Message})
		}
	}
	today := nowFunc().UTC().Truncate(24 * time.Hour)
	for _, e := range s.calendar(ctx, today, today.AddDate(0, 0, 14)) {
		if len(d.Coming) == 6 {
			break
		}
		d.Coming = append(d.Coming, e)
	}
	d.Indexing, d.Now = s.catalogsIndexingNow(ctx), nowFunc()
	return render(c, http.StatusOK, views.DashboardFragment(d, today.Format("2006-01-02")))
}

// indexing refreshes the home page's section of the catalogs being indexed.
func (s *Server) indexing(c *echo.Context) error {
	return render(c, http.StatusOK, views.IndexingSection(s.catalogsIndexingNow(c.Request().Context()), nowFunc()))
}

// catalogsIndexingNow lists the local catalogs with a sync running.
func (s *Server) catalogsIndexingNow(ctx context.Context) []views.Catalog {
	cs := s.catalogs()
	if cs == nil {
		return nil
	}
	var out []views.Catalog
	for _, c := range cs.CatalogInfo(ctx).Catalogs {
		if c.Running {
			out = append(out, c)
		}
	}
	return out
}
