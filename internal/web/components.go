package web

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/kit/schedule"

	"github.com/labstack/echo/v5"

	"github.com/macklus/arrgo/internal/registry"
	"github.com/macklus/arrgo/internal/source/torznab"
	"github.com/macklus/arrgo/internal/store"
	"github.com/macklus/arrgo/internal/web/views"
)

// componentSections maps URL segments to component tables.
var componentSections = []struct {
	Seg, Table, Title string
}{
	{"sources", store.TableSources, "Download sources"},
	{"clients", store.TableClients, "Download clients"},
	{"mediaservers", store.TableMediaServers, "Media servers"},
	{"notifiers", store.TableNotifiers, "Notifications"},
	{"lists", store.TableImportLists, "Import lists"},
}

func (s *Server) componentRoutes(g *echo.Group) {
	for _, sec := range componentSections {
		sec := sec
		if sec.Seg != "sources" { // the Download sources pages are in sources.go
			g.GET("/"+sec.Seg, func(c *echo.Context) error { return s.componentsPage(c, sec.Seg, sec.Table, sec.Title) })
		}
		g.GET("/"+sec.Seg+"/new", func(c *echo.Context) error { return s.componentForm(c, sec.Seg, sec.Table, sec.Title) })
		g.GET("/"+sec.Seg+"/:id", func(c *echo.Context) error { return s.componentForm(c, sec.Seg, sec.Table, sec.Title) })
		g.POST("/"+sec.Seg, func(c *echo.Context) error { return s.componentSave(c, sec.Seg, sec.Table, sec.Title) })
		g.POST("/"+sec.Seg+"/:id/delete", func(c *echo.Context) error { return s.componentDelete(c, sec.Seg, sec.Table) })
	}
	s.sourceRoutes(g)
	g.POST("/sources/:id/poll", func(c *echo.Context) error {
		if s.B != nil && s.B.Indexer != nil {
			s.B.Indexer.PollNow(paramInt(c, "id"))
		}
		return s.redirect(c, sourcesBack(c, ""), "Reading now.")
	})
	g.GET("/sources/:id/items", s.sourceItems)
	g.POST("/sources/:id/toggle", s.sourceToggle)
	g.POST("/sources/:id/loadall", func(c *echo.Context) error {
		back := sourcesBack(c, "")
		if s.B == nil || s.B.Indexer == nil {
			return s.redirect(c, back, "The indexer is not running.")
		}
		if err := s.B.Indexer.LoadAll(c.Request().Context(), paramInt(c, "id")); err != nil {
			return s.redirect(c, back, "Load all: "+err.Error())
		}
		return s.redirect(c, back, "Loading everything the source already has, in the background. The item count updates while it runs.")
	})
	g.GET("/general", s.generalPage)
	g.POST("/general", s.generalSave)
	g.POST("/backup", s.backupNow)
}

func (s *Server) componentsPage(c *echo.Context, seg, table, title string) error {
	comps, err := s.App.Components(c.Request().Context(), table)
	if err != nil {
		return err
	}
	var statuses map[int64]views.SourceStatus
	if table == store.TableSources && s.B != nil && s.B.Indexer != nil {
		statuses = map[int64]views.SourceStatus{}
		counts := s.B.Index.CountBySource(c.Request().Context())
		for _, st := range s.B.Indexer.Statuses() {
			statuses[st.ID] = views.SourceStatus{LastOK: st.LastOK, LastError: st.LastError, NextPoll: st.NextPoll, Items: counts[st.ID], Polling: st.Polling,
				CanLoad: st.CanLoad, Loading: st.Loading, Loaded: st.Loaded}
		}
	}
	return render(c, http.StatusOK, views.Components(s.settingsPage(c, title), seg, comps, registry.SpecsFor(table), statuses))
}

func (s *Server) componentForm(c *echo.Context, seg, table, title string) error {
	comp := store.Component{Type: c.QueryParam("type"), Enabled: true, Interval: int(schedule.Cycle.Seconds()), Config: map[string]string{}}
	if id := paramInt(c, "id"); id > 0 {
		var err error
		if comp, err = s.App.Component(c.Request().Context(), table, id); err != nil {
			return err
		}
	}
	spec, ok := registry.SpecFor(table, comp.Type)
	if !ok {
		return echo.NewHTTPError(http.StatusBadRequest, "unknown type")
	}
	if table == store.TableSources && comp.Type == "telegram" {
		if spec, ok = s.withTelegramAccounts(c.Request().Context(), spec, c.QueryParam("account")); !ok {
			return s.redirect(c, "/settings/sources/telegram", "Add a Telegram account first: channels are read with one of your accounts.")
		}
	}
	if comp.ID == 0 {
		for _, f := range spec.Fields {
			comp.Config[f.Key] = f.Default
		}
	}
	return render(c, http.StatusOK, views.ComponentForm(s.settingsPage(c, title), seg, table, comp, spec, ""))
}

func componentFromForm(c *echo.Context, table string) (store.Component, registry.Spec, bool) {
	comp := store.Component{ID: formInt(c, "id"), Name: strings.TrimSpace(c.FormValue("name")), Type: c.FormValue("type"),
		Enabled: formBool(c, "enabled"), Interval: int(formInt(c, "interval")), Config: map[string]string{}}
	spec, ok := registry.SpecFor(table, comp.Type)
	if !ok {
		return comp, spec, false
	}
	for _, f := range spec.Fields {
		v := c.FormValue("cfg_" + f.Key)
		if f.Type == "bool" {
			v = "false"
			if formBool(c, "cfg_"+f.Key) {
				v = "true"
			}
		}
		comp.Config[f.Key] = strings.TrimSpace(v)
	}
	if vals, err := c.FormValues(); err == nil {
		comp.Events = vals["events"]
	}
	if table == store.TableSources {
		// The form asks for minutes; a source is read at most every 15 minutes, by default
		// every two hours with the other background work.
		comp.Interval *= 60
		if comp.Interval < 15*60 {
			comp.Interval = int(schedule.Cycle.Seconds())
		}
	}
	return comp, spec, true
}

func (s *Server) componentSave(c *echo.Context, seg, table, title string) error {
	ctx := c.Request().Context()
	comp, spec, ok := componentFromForm(c, table)
	if !ok {
		return echo.NewHTTPError(http.StatusBadRequest, "unknown type")
	}
	if table == store.TableSources && comp.Type == "telegram" {
		if spec, ok = s.withTelegramAccounts(ctx, spec, comp.Config["account"]); !ok {
			return s.redirect(c, "/settings/sources/telegram", "Add a Telegram account first: channels are read with one of your accounts.")
		}
		if !slices.Contains(spec.Fields[accountField(spec)].Options, comp.Config["account"]) {
			return render(c, http.StatusUnprocessableEntity, views.ComponentForm(s.page(c, title), seg, table, comp, spec, "Choose the account that reads the channel."))
		}
	}
	// Keep stored secrets when the password field is left empty.
	if comp.ID > 0 {
		if old, err := s.App.Component(ctx, table, comp.ID); err == nil {
			for _, f := range spec.Fields {
				if f.Type == "password" && comp.Config[f.Key] == "" {
					comp.Config[f.Key] = old.Config[f.Key]
				}
			}
		}
	}
	for _, f := range spec.Fields {
		if f.Required && comp.Config[f.Key] == "" {
			return render(c, http.StatusUnprocessableEntity, views.ComponentForm(s.page(c, title), seg, table, comp, spec, f.Label+" is required."))
		}
	}
	if comp.Name == "" {
		return render(c, http.StatusUnprocessableEntity, views.ComponentForm(s.page(c, title), seg, table, comp, spec, "The name is required."))
	}
	if table == store.TableSources && comp.Type == "torznab" && torznab.JackettIndexerOf(comp.Config["url"]) == "all" {
		return render(c, http.StatusUnprocessableEntity, views.ComponentForm(s.page(c, title), seg, table, comp, spec, jackettAllRefused))
	}
	if c.FormValue("action") == "test" {
		msg := "Test passed."
		if err := s.testComponent(ctx, table, comp); err != nil {
			msg = "Test failed: " + err.Error()
		}
		return render(c, http.StatusOK, views.ComponentForm(s.page(c, title), seg, table, comp, spec, msg))
	}
	if _, err := s.App.SaveComponent(ctx, table, comp); err != nil {
		return render(c, http.StatusUnprocessableEntity, views.ComponentForm(s.page(c, title), seg, table, comp, spec, err.Error()))
	}
	s.componentsChanged(ctx, table)
	if table == store.TableSources {
		return s.redirect(c, sourcesBack(c, comp.Type), comp.Name+" saved.")
	}
	return s.redirect(c, "/settings/"+seg, comp.Name+" saved.")
}

// accountField is the index of the account field of a Telegram channel spec.
func accountField(spec registry.Spec) int {
	for i, f := range spec.Fields {
		if f.Key == "account" {
			return i
		}
	}
	return 0
}

func (s *Server) testComponent(ctx context.Context, table string, comp store.Component) error {
	if s.B == nil || s.B.Registry == nil {
		return nil
	}
	tctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	return s.B.Registry.Test(tctx, table, comp)
}

// componentsChanged rebuilds what depends on a component table.
func (s *Server) componentsChanged(ctx context.Context, table string) {
	if s.B == nil {
		return
	}
	if s.B.Registry != nil {
		s.B.Registry.Invalidate()
	}
	if table == store.TableSources && s.B.Indexer != nil {
		if err := s.B.Indexer.Reload(context.WithoutCancel(ctx)); err != nil {
			s.Log.Warn("reload sources", "err", err)
		}
	}
	if s.OnComponentsChanged != nil {
		s.OnComponentsChanged(table)
	}
}

func (s *Server) componentDelete(c *echo.Context, seg, table string) error {
	ctx := c.Request().Context()
	id := paramInt(c, "id")
	back := "/settings/" + seg
	if table == store.TableSources {
		old, _ := s.App.Component(ctx, table, id)
		back = sourcesBack(c, old.Type)
	}
	if err := s.App.DeleteComponent(ctx, table, id); err != nil {
		return err
	}
	if table == store.TableSources && s.B != nil {
		_ = s.B.Index.DeleteSource(ctx, id)
	}
	s.componentsChanged(ctx, table)
	return s.redirect(c, back, "Deleted.")
}

func (s *Server) exclusionsPage(c *echo.Context) error {
	ex, err := s.App.Exclusions(c.Request().Context())
	if err != nil {
		return err
	}
	return render(c, http.StatusOK, views.Exclusions(s.settingsPage(c, "Exclusion list"), ex))
}

func (s *Server) exclusionDelete(c *echo.Context) error {
	if err := s.App.DeleteExclusion(c.Request().Context(), paramInt(c, "id")); err != nil {
		return err
	}
	return s.redirect(c, "/settings/exclusions", "Removed from the exclusion list.")
}

func (s *Server) listsSync(c *echo.Context) error {
	if s.B.SyncLists == nil {
		return s.redirect(c, "/settings/lists", "Import lists are not available.")
	}
	n, err := s.B.SyncLists(c.Request().Context())
	if err != nil {
		return s.redirect(c, "/settings/lists", fmt.Sprintf("Added %d items, with errors: %v", n, err))
	}
	return s.redirect(c, "/settings/lists", fmt.Sprintf("Added %d items.", n))
}

// General settings.
const (
	settingWriteNFO        = "write_nfo"
	settingTMDBKey         = "tmdb_api_key"
	settingUnpackPasswords = "unpack_passwords"
)

func (s *Server) generalPage(c *echo.Context) error {
	ctx := c.Request().Context()
	g := views.General{TMDBKeySet: s.App.Setting(ctx, settingTMDBKey, "") != "", WriteNFO: s.App.Setting(ctx, settingWriteNFO, "") == "true",
		UnpackPasswords: s.App.Setting(ctx, settingUnpackPasswords, ""), Language: s.languageForm(ctx), Debug: s.App.DebugLimit(ctx) > 0}
	if g.Language.Force == "" {
		g.Language.Force = views.ForceNew
	}
	g.ReleaseCountries = s.releaseCountries(ctx)
	kinds := CalendarReleaseKinds(ctx, s.App)
	g.CalendarMovies, g.CalendarTV = slices.Contains(kinds, "movie"), slices.Contains(kinds, "tv")
	g.CalendarMinPopularity = strconv.FormatFloat(CalendarMinPopularity(ctx, s.App), 'f', -1, 64)
	g.LanguageCountry = views.LanguageCountry(g.Language.Language)
	g.TMDBConfigured = s.metadataFor(core.KindMovie)
	if s.B != nil && s.B.TMDBKeySource != nil {
		g.TMDBKeySource = s.B.TMDBKeySource()
	}
	return render(c, http.StatusOK, views.GeneralSettings(s.settingsPage(c, "General"), g))
}

func (s *Server) generalSave(c *echo.Context) error {
	ctx := c.Request().Context()
	nfo := ""
	if formBool(c, "write_nfo") {
		nfo = "true"
	}
	if err := s.App.SetSetting(ctx, settingWriteNFO, nfo); err != nil {
		return err
	}
	if err := s.App.SetSetting(ctx, settingUnpackPasswords, strings.Join(strings.Fields(c.FormValue("unpack_passwords")), "\n")); err != nil {
		return err
	}
	wasDebug := s.App.DebugLimit(ctx) > 0
	if err := s.App.SetSetting(ctx, store.SettingDebugLimit, boolText(formBool(c, "debug"))); err != nil {
		return err
	}
	if wasDebug && !formBool(c, "debug") && s.B != nil && s.B.DebugOff != nil {
		go s.B.DebugOff(context.WithoutCancel(ctx))
	}
	if err := s.saveReleaseCountries(c); err != nil {
		return err
	}
	if err := s.saveCalendarReleases(c); err != nil {
		return err
	}
	before := s.languageForm(ctx)
	if c.FormValue("language") != "" || c.FormValue("force_language") != "" {
		if err := s.saveLanguage(c); err != nil {
			return err
		}
	}
	after := s.languageForm(ctx)
	if after.Force == views.ForceAll && after.Language != "" && before != after && s.B != nil && s.B.ApplyLanguage != nil {
		go s.B.ApplyLanguage(context.WithoutCancel(ctx))
		return s.redirect(c, "/settings/general", "Saved. Your existing library is being renamed to the library language in the background: refresh Plex or Jellyfin once it ends.")
	}
	return s.redirect(c, "/settings/general", "Saved.")
}

// saveCalendarReleases keeps which releases the calendar asks for and how popular they must be.
func (s *Server) saveCalendarReleases(c *echo.Context) error {
	ctx := c.Request().Context()
	if err := s.App.SetSetting(ctx, SettingCalendarMovies, boolText(formBool(c, "calendar_movies"))); err != nil {
		return err
	}
	if err := s.App.SetSetting(ctx, SettingCalendarTV, boolText(formBool(c, "calendar_tv"))); err != nil {
		return err
	}
	pop := ""
	if f, err := strconv.ParseFloat(strings.TrimSpace(c.FormValue("calendar_min_popularity")), 64); err == nil && f >= 0 && f != DefaultCalendarMinPopularity {
		pop = strconv.FormatFloat(f, 'f', -1, 64)
	}
	return s.App.SetSetting(ctx, SettingCalendarMinPopularity, pop)
}

// saveReleaseCountries keeps the countries ticked in Settings → General, in the order of the
// list; none ticked goes back to the country of the library language.
func (s *Server) saveReleaseCountries(c *echo.Context) error {
	vals, _ := c.FormValues()
	ticked := map[string]bool{}
	for _, v := range vals["release_countries"] {
		ticked[v] = true
	}
	var keep []string
	for _, cc := range views.Countries {
		if ticked[cc.Code] {
			keep = append(keep, cc.Code)
		}
	}
	if len(keep) == 1 && keep[0] == views.LanguageCountry(s.App.Setting(c.Request().Context(), SettingLanguage, "")) {
		keep = nil // the default: it follows the library language
	}
	if err := s.App.SetSetting(c.Request().Context(), SettingReleaseCountries, strings.Join(keep, ",")); err != nil {
		return err
	}
	// Only the chosen countries are kept: the calendar never shows the others.
	return s.App.KeepCalendarCountries(c.Request().Context(), s.releaseCountries(c.Request().Context()))
}

func (s *Server) backupNow(c *echo.Context) error {
	if s.B == nil || s.B.Backup == nil {
		return s.redirect(c, "/settings", "Backups are not available.")
	}
	dst, err := s.B.Backup(c.Request().Context())
	if err != nil {
		return s.redirect(c, "/settings", "Backup failed: "+err.Error())
	}
	return s.redirect(c, "/settings/backups", "Backup written to "+dst+".")
}

// sourceItems is the Items cell of a source, reloaded every few seconds while it polls.
func (s *Server) sourceItems(c *echo.Context) error {
	id := paramInt(c, "id")
	st := views.SourceStatus{}
	if s.B != nil && s.B.Indexer != nil {
		for _, ps := range s.B.Indexer.Statuses() {
			if ps.ID == id {
				st = views.SourceStatus{LastOK: ps.LastOK, LastError: ps.LastError, NextPoll: ps.NextPoll, Polling: ps.Polling,
					CanLoad: ps.CanLoad, Loading: ps.Loading, Loaded: ps.Loaded}
			}
		}
		st.Items = s.B.Index.CountBySource(c.Request().Context())[id]
	}
	return render(c, http.StatusOK, views.SourceItems(id, st))
}
