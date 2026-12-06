package web

import (
	"net/http"

	"github.com/labstack/echo/v5"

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
	return render(c, http.StatusOK, views.DashboardFragment(d))
}
