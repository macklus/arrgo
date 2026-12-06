package web

import (
	"fmt"
	"strconv"

	"github.com/labstack/echo/v5"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/store"
)

func (s *Server) tvRoutes(user, admin *echo.Group) {
	admin.POST("/tv/:id/episodes/:eid/monitor", s.episodeMonitor)
	admin.POST("/tv/:id/season/:n/monitor", s.seasonMonitor)
	user.POST("/tv/:id/season/:n/search", s.seasonSearch)
	admin.POST("/tv/:id/refresh", s.seriesRefresh)
}

func (s *Server) series(c *echo.Context) (core.Entity, error) {
	e, err := s.App.Entity(c.Request().Context(), paramInt(c, "id"))
	if err != nil || e.Kind != core.KindTV || e.ParentID != 0 {
		return e, core.ErrNotFound
	}
	return e, nil
}

func (s *Server) episodeMonitor(c *echo.Context) error {
	ctx := c.Request().Context()
	sr, err := s.series(c)
	if err != nil {
		return err
	}
	ep, err := s.App.Entity(ctx, paramInt(c, "eid"))
	if err != nil || ep.ParentID != sr.ID {
		return core.ErrNotFound
	}
	if err := s.App.SetMonitored(ctx, ep.ID, !ep.Monitored); err != nil {
		return err
	}
	_ = s.B.Engine.EnsureJobs(ctx, sr.ID)
	return s.redirect(c, entityURL(sr), "")
}

func (s *Server) seasonMonitor(c *echo.Context) error {
	ctx := c.Request().Context()
	sr, err := s.series(c)
	if err != nil {
		return err
	}
	n, _ := strconv.Atoi(c.Param("n"))
	on := formBool(c, "on")
	eps, _ := s.App.Entities(ctx, store.EntityFilter{ParentID: sr.ID, Season: n})
	for _, ep := range eps {
		if ep.Season == n {
			_ = s.App.SetMonitored(ctx, ep.ID, on)
		}
	}
	_ = s.B.Engine.EnsureJobs(ctx, sr.ID)
	state := "unmonitored"
	if on {
		state = "monitored"
	}
	return s.redirect(c, entityURL(sr), fmt.Sprintf("Season %d %s.", n, state))
}

func (s *Server) seasonSearch(c *echo.Context) error {
	sr, err := s.series(c)
	if err != nil {
		return err
	}
	n, _ := strconv.Atoi(c.Param("n"))
	if err := s.B.Engine.SearchSeason(c.Request().Context(), sr.ID, n, true); err != nil {
		return s.redirect(c, entityURL(sr), "Search finished with errors: "+err.Error())
	}
	return s.redirect(c, entityURL(sr), fmt.Sprintf("Season %d searched.", n))
}

func (s *Server) seriesRefresh(c *echo.Context) error {
	sr, err := s.series(c)
	if err != nil {
		return err
	}
	n, err := s.B.Engine.RefreshSeries(c.Request().Context(), sr.ID)
	if err != nil {
		return s.redirect(c, entityURL(sr), "Refresh failed: "+err.Error())
	}
	return s.redirect(c, entityURL(sr), fmt.Sprintf("Refreshed: %d new episodes.", n))
}
