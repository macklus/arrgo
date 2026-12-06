package web

import (
	"net/http"

	"github.com/labstack/echo/v5"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/web/views"
)

// uiRoutes registers the pages every logged-in user can open.
func (s *Server) uiRoutes(g *echo.Group) {
	g.GET("/ui/dashboard", s.dashboard)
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
	wanted, _ := s.App.Jobs(ctx, 0, core.StateWanted)
	d.Wanted = len(wanted)
	d.Queue = len(s.queueRows(ctx))
	if s.B.Health != nil {
		for _, h := range s.B.Health.Problems() {
			d.Health = append(d.Health, h.Name+": "+h.Message)
		}
	}
	return render(c, http.StatusOK, views.DashboardFragment(d))
}
