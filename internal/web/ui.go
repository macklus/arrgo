package web

import (
	"context"
	"net/http"
	"slices"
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
	month := time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, time.UTC)
	d.Indexing = s.indexingNow(ctx)
	d.Calendar = views.CalendarView{Today: today, Month: month,
		Entries: s.calendar(ctx, month.AddDate(0, 0, -7), month.AddDate(0, 1, 7), true)}
	s.calendarControls(c, &d.Calendar, "/", month.AddDate(0, 0, -7), month.AddDate(0, 1, 7), month.Format("January 2006"))
	return render(c, http.StatusOK, views.DashboardFragment(d))
}

// indexing refreshes the home page's section of the catalogs being indexed.
func (s *Server) indexing(c *echo.Context) error {
	return render(c, http.StatusOK, views.IndexingSection(s.indexingNow(c.Request().Context())))
}

// indexingNow lists the local catalogs with a sync running, the sources being read and the
// library folders being scanned, and whether that work waits for a busy machine.
func (s *Server) indexingNow(ctx context.Context) views.Indexing {
	x := views.Indexing{Now: nowFunc()}
	if cs := s.catalogs(); cs != nil {
		var next []views.Catalog
		for _, c := range cs.CatalogInfo(ctx).Catalogs {
			switch {
			case c.Waiting:
				next = append(next, c)
			case c.Running:
				x.Catalogs = append(x.Catalogs, c)
			}
		}
		// The waiting ones take their turn in the order they were started.
		slices.SortStableFunc(next, func(a, b views.Catalog) int { return a.Since.Compare(b.Since) })
		for _, c := range next {
			x.Next = append(x.Next, c.Label)
		}
	}
	if s.B != nil && s.B.Indexer != nil {
		for _, st := range s.B.Indexer.Statuses() {
			if st.Polling || st.Loading {
				x.Sources = append(x.Sources, views.SourceIndexing{Name: st.Name, Loading: st.Loading, Loaded: st.Loaded})
			}
		}
	}
	if s.B != nil && s.B.Scanner != nil {
		for _, a := range s.B.Scanner.Active() {
			x.Scans = append(x.Scans, views.ScanIndexing{Root: a.Root, Probing: a.Probing, Done: a.Done, Total: a.Total})
		}
	}
	if s.B != nil && s.B.CalendarProgress != nil {
		if label, done, total, running := s.B.CalendarProgress(); running {
			x.Calendar = &views.CalendarIndexing{Label: label, Done: done, Total: total}
		}
	}
	if s.B != nil && len(x.Catalogs)+len(x.Next)+len(x.Sources)+len(x.Scans) > 0 {
		x.Paused, _ = s.B.Load.Paused()
	}
	return x
}
