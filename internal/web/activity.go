package web

import (
	"context"
	"net/http"
	"time"

	"github.com/labstack/echo/v5"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/store"
	"github.com/macklus/arrgo/internal/web/views"
)

// nowFunc is replaceable in tests.
var nowFunc = time.Now

func (s *Server) activityRoutes(viewer, user, admin *echo.Group) {
	viewer.GET("/queue", s.queuePage)
	viewer.GET("/ui/queue", s.queueFragment)
	viewer.GET("/wanted", s.wantedPage)
	viewer.GET("/history", s.historyPage)
	viewer.GET("/blocklist", s.blocklistPage)
	user.POST("/wanted/search", s.wantedSearchAll)
	admin.POST("/queue/:id/remove", s.queueRemove)
	admin.POST("/blocklist/:id/delete", s.blocklistDelete)
}

// queueRows returns the active downloads with their titles.
func (s *Server) queueRows(ctx context.Context) []views.QueueRow {
	jobs, _ := s.App.Jobs(ctx, 200, core.StateSearching, core.StateGrabbed, core.StateDownloading, core.StateDownloaded,
		core.StateVerifying, core.StateUnpacking, core.StateImporting)
	rows := make([]views.QueueRow, 0, len(jobs))
	for _, j := range jobs {
		rows = append(rows, views.QueueRow{Job: j, Title: s.jobTitle(ctx, j), URL: s.jobURL(ctx, j)})
	}
	return rows
}

func (s *Server) jobTitle(ctx context.Context, j store.JobRow) string {
	e, err := s.App.Entity(ctx, j.EntityID)
	if err != nil {
		return j.Release.Title
	}
	if e.ParentID > 0 {
		if p, err := s.App.Entity(ctx, e.ParentID); err == nil {
			return views.ChildTitle(p, e)
		}
	}
	return views.EntityTitle(e)
}

func (s *Server) jobURL(ctx context.Context, j store.JobRow) string {
	e, err := s.App.Entity(ctx, j.EntityID)
	if err != nil {
		return ""
	}
	if e.ParentID > 0 {
		if p, err := s.App.Entity(ctx, e.ParentID); err == nil {
			return entityURL(p)
		}
	}
	return entityURL(e)
}

func (s *Server) queuePage(c *echo.Context) error {
	return render(c, http.StatusOK, views.Queue(s.settingsPage(c, "Queue"), s.queueRows(c.Request().Context())))
}

func (s *Server) queueFragment(c *echo.Context) error {
	p := s.page(c, "Queue")
	return render(c, http.StatusOK, views.QueueTable(p, s.queueRows(c.Request().Context())))
}

func (s *Server) queueRemove(c *echo.Context) error {
	if err := s.B.Engine.Cancel(c.Request().Context(), paramInt(c, "id"), formBool(c, "block")); err != nil {
		return s.redirect(c, "/queue", "Cannot remove: "+err.Error())
	}
	return s.redirect(c, "/queue", "Removed from the queue.")
}

func (s *Server) wantedPage(c *echo.Context) error {
	ctx := c.Request().Context()
	jobs, _ := s.App.Jobs(ctx, 500, core.StateWanted)
	rows := make([]views.QueueRow, 0, len(jobs))
	for _, j := range jobs {
		rows = append(rows, views.QueueRow{Job: j, Title: s.jobTitle(ctx, j), URL: s.jobURL(ctx, j)})
	}
	return render(c, http.StatusOK, views.Wanted(s.settingsPage(c, "Wanted"), rows))
}

func (s *Server) wantedSearchAll(c *echo.Context) error {
	go s.B.Engine.Backlog(context.WithoutCancel(c.Request().Context()))
	return s.redirect(c, "/wanted", "Searching every wanted item in the background.")
}

func (s *Server) historyPage(c *echo.Context) error {
	page := max(int(queryInt(c, "page", 1)), 1)
	h, err := s.App.History(c.Request().Context(), 0, 100, (page-1)*100)
	if err != nil {
		return err
	}
	return render(c, http.StatusOK, views.History(s.settingsPage(c, "History"), h, page))
}

func (s *Server) blocklistPage(c *echo.Context) error {
	b, err := s.App.Blocklist(c.Request().Context(), 500)
	if err != nil {
		return err
	}
	return render(c, http.StatusOK, views.Blocklist(s.settingsPage(c, "Blocklist"), b))
}

func (s *Server) blocklistDelete(c *echo.Context) error {
	if err := s.App.Unblock(c.Request().Context(), paramInt(c, "id")); err != nil {
		return err
	}
	return s.redirect(c, "/blocklist", "Removed from the blocklist.")
}
