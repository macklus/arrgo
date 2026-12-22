package web

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"github.com/labstack/echo/v5"

	"github.com/macklus/arrgo/internal/registry"
	"github.com/macklus/arrgo/internal/store"
	"github.com/macklus/arrgo/internal/web/views"
)

// sourceRoutes are the pages of Settings → Download sources: the tiles and one page per kind
// (Telegram has its own, with its accounts). Adding, editing and deleting a source go through
// the component routes.
func (s *Server) sourceRoutes(g *echo.Group) {
	g.GET("/sources", s.sourcesPage)
	for _, k := range views.SourceKinds {
		if k.Type == "telegram" {
			continue
		}
		g.GET("/sources/"+k.Type, func(c *echo.Context) error { return s.sourceKindPage(c, k) })
	}
}

// sourceStatuses are the read states of every source, by id.
func (s *Server) sourceStatuses(ctx context.Context) map[int64]views.SourceStatus {
	out := map[int64]views.SourceStatus{}
	if s.B == nil || s.B.Indexer == nil {
		return out
	}
	counts := s.B.Index.CountBySource(ctx)
	for _, st := range s.B.Indexer.Statuses() {
		out[st.ID] = views.SourceStatus{LastOK: st.LastOK, LastError: st.LastError, NextPoll: st.NextPoll, Items: counts[st.ID], Polling: st.Polling,
			CanLoad: st.CanLoad, Loading: st.Loading, Loaded: st.Loaded}
	}
	return out
}

// sourcesData gathers the sources (of one type, or all when typ is "") and their states.
func (s *Server) sourcesData(ctx context.Context, typ string) (views.Sources, error) {
	comps, err := s.App.Components(ctx, store.TableSources)
	if err != nil {
		return views.Sources{}, err
	}
	d := views.Sources{Status: s.sourceStatuses(ctx)}
	for _, c := range comps {
		if typ == "" || c.Type == typ {
			d.Sources = append(d.Sources, c)
		}
	}
	accs, err := s.App.TelegramAccounts(ctx)
	if err != nil {
		return d, err
	}
	for _, a := range accs {
		d.Accounts = append(d.Accounts, views.TGAccount{ID: a.ID, Name: a.Name, Phone: a.Phone})
	}
	return d, nil
}

func (s *Server) sourcesPage(c *echo.Context) error {
	d, err := s.sourcesData(c.Request().Context(), "")
	if err != nil {
		return err
	}
	return render(c, http.StatusOK, views.SourcesPage(s.settingsPage(c, "Download sources"), d))
}

func (s *Server) sourceKindPage(c *echo.Context, k views.SourceKind) error {
	ctx := c.Request().Context()
	d, err := s.sourcesData(ctx, k.Type)
	if err != nil {
		return err
	}
	d.Notes = s.sourceNotes(ctx, k.Type)
	return render(c, http.StatusOK, views.SourceTypePage(s.settingsPage(c, "Download sources"), k, d))
}

// sourceNotes are what a kind of source still needs to be of use.
func (s *Server) sourceNotes(ctx context.Context, typ string) []string {
	has := func(types ...string) bool {
		comps, _ := s.App.Components(ctx, store.TableClients)
		for _, c := range comps {
			for _, t := range types {
				if c.Type == t && c.Enabled {
					return true
				}
			}
		}
		return false
	}
	switch typ {
	case "torznab":
		if !has("qbittorrent") {
			return []string{"Torrents are downloaded with qBittorrent, and none is set up: add it in Settings → Download clients."}
		}
	case "newznab":
		if !has("sabnzbd", "nzbget") {
			return []string{"NZB files are downloaded with SABnzbd or NZBGet, and none is set up: add one in Settings → Download clients."}
		}
	}
	return nil
}

// sourcesBack is where a source action returns: the page it was made from, else the page of
// the source's kind.
func sourcesBack(c *echo.Context, typ string) string {
	if b := c.FormValue("back"); b == "/settings/sources" || strings.HasPrefix(b, "/settings/sources/") && !strings.Contains(b, "//") {
		return b
	}
	if _, ok := views.SourceKindOf(typ); ok {
		return "/settings/sources/" + typ
	}
	return "/settings/sources"
}

// withTelegramAccounts fills the account choice of a Telegram channel: the accounts, the
// first one (or ?account=) by default. ok is false when there is no account yet.
func (s *Server) withTelegramAccounts(ctx context.Context, spec registry.Spec, preferred string) (registry.Spec, bool) {
	accs, _ := s.App.TelegramAccounts(ctx)
	if len(accs) == 0 {
		return spec, false
	}
	fields := make([]registry.Field, len(spec.Fields))
	copy(fields, spec.Fields)
	for i, f := range fields {
		if f.Key != "account" {
			continue
		}
		f.Options, f.Labels = nil, map[string]string{}
		for _, a := range accs {
			id := strconv.FormatInt(a.ID, 10)
			f.Options = append(f.Options, id)
			f.Labels[id] = a.Name
			if id == preferred || f.Default == "" {
				f.Default = id
			}
		}
		fields[i] = f
	}
	spec.Fields = fields
	return spec, true
}
