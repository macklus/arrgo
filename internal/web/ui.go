package web

import (
	"context"
	"net/http"
	"slices"
	"time"

	"github.com/labstack/echo/v5"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/kit/auth"
	"github.com/macklus/arrgo/internal/store"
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
	admin := auth.Role(currentUser(c).Role).Can(auth.RoleAdmin)
	d.NoSources = s.noSources(ctx, admin)
	if admin {
		d.Steps = s.setupTasks(ctx, len(rs) > 0, d.Movies+d.Series+d.Albums+d.Books+d.Games > 0)
	}
	if s.B.Health != nil {
		for _, h := range s.B.Health.Problems() {
			d.Health = append(d.Health, views.HealthItem{Name: h.Name, Level: h.Level, Message: h.Message})
		}
	}
	today := nowFunc().UTC().Truncate(24 * time.Hour)
	month := time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, time.UTC)
	d.Indexing = s.indexingNow(ctx)
	d.Indexing.SkipCSRF = s.skipCSRF(c)
	d.Calendar = views.CalendarView{Today: today, Month: month,
		Entries: s.calendar(ctx, month.AddDate(0, 0, -7), month.AddDate(0, 1, 7), true, "")}
	s.calendarControls(c, &d.Calendar, "/", month.AddDate(0, 0, -7), month.AddDate(0, 1, 7), month.Format("January 2006"))
	return render(c, http.StatusOK, views.DashboardFragment(d))
}

// noSources is the home page's warning when no download source is enabled (nil = there is one).
func (s *Server) noSources(ctx context.Context, admin bool) *views.NoSources {
	cs, _ := s.App.Components(ctx, store.TableSources)
	for _, c := range cs {
		if c.Enabled {
			return nil
		}
	}
	return &views.NoSources{Disabled: len(cs) > 0, Admin: admin}
}

// setupTasks are the steps towards the first download, for the home page.
func (s *Server) setupTasks(ctx context.Context, roots, items bool) []views.SetupTask {
	enabled := func(table string) (n int, types map[string]bool) {
		types = map[string]bool{}
		cs, _ := s.App.Components(ctx, table)
		for _, c := range cs {
			if c.Enabled {
				n++
				types[c.Type] = true
			}
		}
		return n, types
	}
	nSources, srcTypes := enabled(store.TableSources)
	nClients, _ := enabled(store.TableClients)
	nMedia, _ := enabled(store.TableMediaServers)
	// Telegram, YouTube and digital libraries are downloaded by arrgo itself.
	native := srcTypes["telegram"] || srcTypes["youtube"] || srcTypes["library"]
	return []views.SetupTask{
		{Label: "Where your movies and series go", Help: "The folders of your library (the ones Jellyfin or Plex read).",
			Href: "/settings/roots", Action: "Choose folders", Done: roots},
		{Label: "Where downloads come from", Help: "Your Prowlarr or Jackett, a Telegram channel, YouTube…",
			Href: "/settings/sources", Action: "Add a source", Done: nSources > 0},
		{Label: "The program that downloads", Help: "qBittorrent for torrents (Telegram and YouTube need nothing else).",
			Href: "/settings/clients", Action: "Connect qBittorrent", Done: nClients > 0 || (native && nSources > 0)},
		{Label: "Tell Jellyfin or Plex", Help: "So new files show up there at once.", Href: "/settings/mediaservers",
			Action: "Connect", Done: nMedia > 0, Optional: true},
		{Label: "Add your first movie or series", Help: "Type a title in the search box at the top and press Download.",
			Done: items},
	}
}

// indexing refreshes the home page's section of the catalogs being indexed.
func (s *Server) indexing(c *echo.Context) error {
	x := s.indexingNow(c.Request().Context())
	x.SkipCSRF = s.skipCSRF(c)
	return render(c, http.StatusOK, views.IndexingSection(x))
}

// skipCSRF is the CSRF token of the home page's Skip buttons, for administrators only.
func (s *Server) skipCSRF(c *echo.Context) string {
	if p := s.page(c, ""); p.Can("admin") {
		return p.CSRF
	}
	return ""
}

// catalogsWorking lists the local catalogs with a run going on (indexing, importing,
// updating) and, by label, the ones waiting their turn.
func (s *Server) catalogsWorking(ctx context.Context) views.Indexing {
	x := views.Indexing{Now: nowFunc()}
	if cs := s.catalogs(); cs != nil {
		var next []views.Catalog
		for _, c := range cs.CatalogActivity(ctx) {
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
			x.Next = append(x.Next, c.Label+" ("+c.TaskLabel()+")")
		}
		x.Waiting = next
	}
	return x
}

// indexingNow lists the local catalogs with a sync running, the sources being read and the
// library folders being scanned, and whether that work waits for a busy machine.
func (s *Server) indexingNow(ctx context.Context) views.Indexing {
	x := s.catalogsWorking(ctx)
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
