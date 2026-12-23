package web

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/labstack/echo/v5"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/kit/schedule"
	"github.com/macklus/arrgo/internal/registry"
	"github.com/macklus/arrgo/internal/source/torznab"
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
	g.POST("/sources/jackett", s.jackettImport)
}

// jackettImport adds every indexer configured in Jackett as a source of its own: a Torznab
// indexer (read and searched) or an RSS feed (new releases only), as chosen. Indexers already
// added that way are skipped, so it can be run again after adding indexers to Jackett.
func (s *Server) jackettImport(c *echo.Context) error {
	ctx := c.Request().Context()
	mode := c.FormValue("mode")
	if mode != "rss" {
		mode = "torznab"
	}
	back := "/settings/sources/" + mode
	base, err := torznab.JackettBase(c.FormValue("url"))
	if err != nil {
		return s.redirect(c, back, capitalizeFirst(err.Error())+".")
	}
	comps, err := s.App.Components(ctx, store.TableSources)
	if err != nil {
		return err
	}
	key := strings.TrimSpace(c.FormValue("api_key"))
	if key == "" {
		key = jackettKey(comps, base)
	}
	if key == "" {
		return s.redirect(c, back, "Enter the API key of Jackett (top right of its dashboard).")
	}
	cats := strings.Join(strings.Fields(strings.ReplaceAll(c.FormValue("categories"), ",", " ")), ",")
	if cats == "" {
		cats = "2000,5000"
	}
	var f core.Fetcher
	if s.B != nil && s.B.Registry != nil {
		f = s.B.Registry.Fetch
	}
	lctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	indexers, err := torznab.JackettIndexers(lctx, f, base, key)
	cancel()
	if err != nil {
		return s.redirect(c, back, err.Error())
	}
	if len(indexers) == 0 {
		return s.redirect(c, back, "Jackett has no indexer configured yet: add them in Jackett first.")
	}
	names, have := map[string]bool{}, map[string]bool{}
	var all []store.Component // Jackett's "all" address added as a Torznab source
	for _, comp := range comps {
		names[comp.Name] = true
		if !strings.HasPrefix(comp.Get("url"), base+"/") {
			continue
		}
		switch id := torznab.JackettIndexerOf(comp.Get("url")); {
		case id == "all":
			if comp.Type == "torznab" && comp.Enabled {
				all = append(all, comp)
			}
		case comp.Type == mode && id != "":
			have[id] = true
		}
	}
	added, skipped := 0, 0
	for _, ix := range indexers {
		if have[ix.ID] {
			skipped++
			continue
		}
		tag := ifText(mode == "rss", "RSS", "Jackett")
		name := ix.Title
		for i := 1; names[name]; i++ {
			name = fmt.Sprintf("%s (%s)", ix.Title, tag)
			if i > 1 {
				name = fmt.Sprintf("%s (%s %d)", ix.Title, tag, i)
			}
		}
		comp := store.Component{Name: name, Type: mode, Enabled: true, Interval: int(schedule.Cycle.Seconds()), Config: map[string]string{}}
		if mode == "rss" {
			comp.Config["url"] = torznab.JackettRSSURL(base, ix.ID, key, intList(cats))
			comp.Config["usenet"] = "false"
		} else {
			comp.Config["url"] = torznab.JackettTorznabURL(base, ix.ID)
			comp.Config["api_key"] = key
			comp.Config["categories"] = cats
		}
		if _, err := s.App.SaveComponent(ctx, store.TableSources, comp); err != nil {
			return s.redirect(c, back, fmt.Sprintf("Added %d indexers; %s failed: %v", added, ix.Title, err))
		}
		names[name] = true
		added++
	}
	// Every indexer is now a source of its own: the aggregate would read them all a second time.
	disabled := 0
	if mode == "torznab" {
		for _, comp := range all {
			comp.Enabled = false
			if _, err := s.App.SaveComponent(ctx, store.TableSources, comp); err == nil {
				disabled++
			}
		}
	}
	if added > 0 || disabled > 0 {
		s.componentsChanged(ctx, store.TableSources)
		s.Log.Info("jackett indexers added", "count", added, "as", mode, "by", currentUser(c).Username)
	}
	msg := fmt.Sprintf("Added %d of the %d indexers of Jackett as %s.", added, len(indexers), ifText(mode == "rss", "RSS feeds", "Torznab indexers"))
	if skipped > 0 {
		msg += fmt.Sprintf(" %d were already added.", skipped)
	}
	if disabled > 0 {
		msg += " The source with Jackett's “all” address was disabled (it would read every indexer twice): delete it when you no longer need it."
	} else if len(all) > 0 {
		msg += " Jackett's “all” address is also a source: delete it, or every indexer is read twice."
	}
	return s.redirect(c, back, msg)
}

// jackettAllRefused is why a Torznab source cannot read Jackett's "all" address.
const jackettAllRefused = "Jackett's “all” address reads every indexer as one source, which cannot be disabled or deleted indexer by indexer. Use “Add every indexer of Jackett” on the Torznab page: one source per indexer."

// sourceToggle enables or disables a source from the tables.
func (s *Server) sourceToggle(c *echo.Context) error {
	ctx := c.Request().Context()
	comp, err := s.App.Component(ctx, store.TableSources, paramInt(c, "id"))
	if err != nil {
		return echo.NewHTTPError(http.StatusNotFound, "no such source")
	}
	back := sourcesBack(c, comp.Type)
	if !comp.Enabled && comp.Type == "torznab" && torznab.JackettIndexerOf(comp.Get("url")) == "all" {
		return s.redirect(c, back, jackettAllRefused)
	}
	comp.Enabled = !comp.Enabled
	if _, err := s.App.SaveComponent(ctx, store.TableSources, comp); err != nil {
		return s.redirect(c, back, err.Error())
	}
	s.componentsChanged(ctx, store.TableSources)
	return s.redirect(c, back, comp.Name+ifText(comp.Enabled, " enabled.", " disabled: it is no longer read nor searched."))
}

// jackettKey is the API key of a Torznab source already reading this Jackett.
func jackettKey(comps []store.Component, base string) string {
	for _, c := range comps {
		if c.Type == "torznab" && strings.HasPrefix(c.Get("url"), base+"/") && c.Get("api_key") != "" {
			return c.Get("api_key")
		}
	}
	return ""
}

// jackettAddress is the Jackett that existing sources read, offered to the import form.
func jackettAddress(comps []store.Component) (base string, hasKey bool) {
	for _, c := range comps {
		if torznab.JackettIndexerOf(c.Get("url")) != "" {
			if b, err := torznab.JackettBase(c.Get("url")); err == nil {
				return b, jackettKey(comps, b) != ""
			}
		}
	}
	return "", false
}

func ifText(cond bool, yes, no string) string {
	if cond {
		return yes
	}
	return no
}

func intList(s string) []int {
	var out []int
	for _, p := range strings.Split(s, ",") {
		if n, err := strconv.Atoi(strings.TrimSpace(p)); err == nil {
			out = append(out, n)
		}
	}
	return out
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
	if k.Type == "torznab" || k.Type == "rss" {
		all, _ := s.App.Components(ctx, store.TableSources)
		d.JackettURL, d.JackettKey = jackettAddress(all)
	}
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
