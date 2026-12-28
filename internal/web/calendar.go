package web

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/labstack/echo/v5"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/store"
	"github.com/macklus/arrgo/internal/web/views"
)

func (s *Server) calendarRoutes(viewer, user *echo.Group, api *echo.Group) {
	viewer.GET("/calendar", s.calendarPage)
	user.POST("/calendar/refresh", s.calendarRefresh)
	api.GET("/calendar", s.apiCalendar)
	api.GET("/calendar.ics", s.calendarICS)
}

// calendar lists episodes airing and movies released between from and to: those of the
// library and, with all, the releases asked to the providers that the library does not have;
// with typ, only that kind of release (views.ReleaseTypes).
func (s *Server) calendar(ctx context.Context, from, to time.Time, all bool, typ string) []views.CalendarEntry {
	out := s.calendarAll(ctx, from, to, all)
	if typ == "" {
		return out
	}
	return slices.DeleteFunc(out, func(e views.CalendarEntry) bool { return e.Release != typ })
}

// calendarType is the type filter asked for ("" = all, also for anything unknown).
func calendarType(c *echo.Context) string {
	if t := c.QueryParam("type"); views.ValidReleaseType(t) {
		return t
	}
	return ""
}

func (s *Server) calendarAll(ctx context.Context, from, to time.Time, all bool) []views.CalendarEntry {
	var out []views.CalendarEntry
	in := func(d string) (time.Time, bool) {
		t, err := time.Parse("2006-01-02", d)
		return t, err == nil && !t.Before(from) && !t.After(to)
	}
	countries := s.releaseCountries(ctx)
	have := map[string]bool{} // "movie:603", "tv:1399": in the library
	// Only what the calendar shows of each movie: a big library is read in milliseconds.
	movies, _ := s.App.CalendarMovies(ctx)
	for _, m := range movies {
		if id := m.IDs["tmdb"]; id != "" {
			have["movie:"+id] = true
		}
		movie := func(d time.Time, release, what, uid, country string) views.CalendarEntry {
			return views.CalendarEntry{Date: d, Title: views.EntityTitle(m), What: what, Release: release, URL: entityURL(m),
				EntityID: m.ID, UID: uid, Kind: string(m.Kind), Image: m.ImageRefs["poster"], Country: country}
		}
		// The dates of the chosen countries; the provider's own dates when none of them has one.
		rd, known := core.ParseReleaseDates(m.Extra[core.ExtraReleaseDates]), false
		for _, cc := range countries {
			r := rd[cc]
			flag := ""
			if len(countries) > 1 {
				flag = cc
			}
			for _, kd := range [][2]string{{"theatrical", r.Theatrical}, {"digital", r.Digital}, {"physical", r.Physical}} {
				if kd[1] == "" {
					continue
				}
				known = true
				if d, ok := in(kd[1]); ok {
					out = append(out, movie(d, kd[0], releaseWhat[kd[0]], fmt.Sprintf("arrgo-%d-%s-%s", m.ID, kd[0], strings.ToLower(cc)), flag))
				}
			}
		}
		if known {
			continue
		}
		// The provider's release date is the one in cinemas.
		for _, key := range [][2]string{{"release_date", "theatrical"}, {"digital_release", "digital"}} {
			if d, ok := in(m.Extra[key[0]]); ok {
				out = append(out, movie(d, key[1], strings.ReplaceAll(key[0], "_", " "), fmt.Sprintf("arrgo-%d-%s", m.ID, key[0]), ""))
			}
		}
	}
	series, _ := s.App.Entities(ctx, store.EntityFilter{Kind: core.KindTV, ParentID: -1})
	byID := make(map[int64]core.Entity, len(series))
	for _, sr := range series {
		byID[sr.ID] = sr
		if id := sr.IDs["tmdb"]; id != "" {
			have["tv:"+id] = true
		}
	}
	eps, _ := s.App.EpisodesAiring(ctx, from.Format("2006-01-02"), to.Format("2006-01-02"))
	for _, ep := range eps {
		sr, ok := byID[ep.ParentID]
		if !ok {
			continue
		}
		if d, ok := in(ep.Extra["air_date"]); ok {
			out = append(out, views.CalendarEntry{Date: d, Title: views.ChildTitle(sr, ep), What: "airs", Release: "tv", URL: entityURL(sr),
				EntityID: ep.ID, Monitored: ep.Monitored, UID: fmt.Sprintf("arrgo-%d", ep.ID),
				Kind: string(sr.Kind), Image: sr.ImageRefs["poster"]})
		}
	}
	// Which of them are downloaded: one query for the whole period, not one per entry.
	ids := make([]int64, 0, len(out))
	for _, e := range out {
		ids = append(ids, e.EntityID)
	}
	if files, err := s.App.WithFiles(ctx, ids); err == nil {
		for i := range out {
			out[i].HasFile = files[out[i].EntityID]
		}
	}
	if all {
		out = append(out, s.releaseEntries(ctx, from, to, countries, have)...)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Date.Before(out[j].Date) })
	return out
}

// releaseEntries are the releases asked to the providers for the period that the library does
// not have, of the kinds and countries chosen now and popular enough.
func (s *Server) releaseEntries(ctx context.Context, from, to time.Time, countries []string, have map[string]bool) []views.CalendarEntry {
	kinds := CalendarReleaseKinds(ctx, s.App)
	rs, err := s.App.CalendarReleases(ctx, from.Format("2006-01-02"), to.Format("2006-01-02"), CalendarMinPopularity(ctx, s.App))
	if err != nil {
		return nil
	}
	var out []views.CalendarEntry
	for _, r := range rs {
		if have[r.Kind+":"+r.TMDBID] || !slices.Contains(kinds, r.Kind) || !slices.Contains(countries, r.Country) {
			continue
		}
		d, err := time.Parse("2006-01-02", r.Day)
		if err != nil {
			continue
		}
		title := r.Title
		if r.Year > 0 {
			title += fmt.Sprintf(" (%d)", r.Year)
		}
		e := views.CalendarEntry{Date: d, Title: title, What: releaseWhat[r.What], Release: r.What, Kind: r.Kind, Image: r.Poster,
			NotInLibrary: true, AddKind: r.Kind, AddKey: "tmdb:" + r.TMDBID, Query: r.Title,
			UID: fmt.Sprintf("arrgo-r-%s-%s-%s-%s", r.Kind, r.TMDBID, r.What, strings.ToLower(r.Country))}
		if r.Kind == "tv" {
			e.Title = fmt.Sprintf("%s S%02dE%02d", r.Title, r.Season, r.Episode)
			if r.EpisodeTitle != "" {
				e.Title += " - " + r.EpisodeTitle
			}
			e.What, e.Release, e.UID = "airs", "tv", fmt.Sprintf("arrgo-r-tv-%s-%d-%d", r.TMDBID, r.Season, r.Episode)
		}
		if len(countries) > 1 {
			e.Country = r.Country
		}
		e.URL = "/search?q=" + url.QueryEscape(r.Title)
		out = append(out, e)
	}
	return out
}

// calendarRefresh asks the providers again, in the background, for the dates of the period
// the calendar shows (from, to and its label come from the button), and goes back to the page
// it was asked from (the calendar or the home page), where the home page shows its progress.
func (s *Server) calendarRefresh(c *echo.Context) error {
	back := c.FormValue("back")
	if back != "/" && !strings.HasPrefix(back, "/calendar") || strings.Contains(back, "//") {
		back = "/calendar"
	}
	if s.B == nil || s.B.RefreshCalendar == nil {
		return s.redirect(c, back, "Updating the calendar is not available.")
	}
	from, err1 := time.Parse("2006-01-02", c.FormValue("from"))
	to, err2 := time.Parse("2006-01-02", c.FormValue("to"))
	if err1 != nil || err2 != nil || to.Before(from) || to.Sub(from) > 62*24*time.Hour {
		return s.redirect(c, back, "Choose the month to update on the calendar.")
	}
	label := strings.TrimSpace(c.FormValue("label"))
	if label == "" || len(label) > 60 {
		label = from.Format("2 Jan") + " – " + to.Format("2 Jan 2006")
	}
	if s.B.TMDBKeySource != nil && s.B.TMDBKeySource() == "" {
		return s.redirect(c, back, "No TMDB key in use: the calendar asks TMDB for release and air dates. Connect IMDb or enter a TMDB key in Settings → Metadata providers.")
	}
	if !s.B.RefreshCalendar(context.WithoutCancel(c.Request().Context()), from, to, label) {
		return s.redirect(c, back, "The calendar is already being updated.")
	}
	s.Log.Info("calendar refresh asked", "period", label, "by", currentUser(c).Username)
	return s.redirect(c, back, "Updating "+label+": arrgo asks the providers again for its release and air dates. The home page shows how it goes.")
}

// calendarControls fills what the Update button needs: the period shown and its label.
func (s *Server) calendarControls(c *echo.Context, v *views.CalendarView, back string, from, to time.Time, label string) {
	p := s.page(c, "")
	v.CSRF, v.CanRefresh, v.Back = p.CSRF, p.Can("user") && s.B != nil && s.B.RefreshCalendar != nil, back
	v.CanAdd = p.Can("admin")
	v.From, v.To, v.Label = from.Format("2006-01-02"), to.Format("2006-01-02"), label
	if s.B != nil && s.B.CalendarProgress != nil {
		_, _, _, v.Refreshing = s.B.CalendarProgress()
	}
}

// releaseWhat names the kinds of movie release in the calendar.
var releaseWhat = map[string]string{"theatrical": "in cinemas", "digital": "digital", "physical": "DVD / Blu-ray"}

// SettingReleaseCountries are the countries whose release dates the calendar shows, comma
// separated ("" = the country of the library language).
const SettingReleaseCountries = "calendar.countries"

// Settings of the releases the calendar asks the providers for, also those not in the library.
const (
	SettingCalendarMovies        = "calendar.releases.movies"         // "false" = off (default on)
	SettingCalendarTV            = "calendar.releases.tv"             // "false" = off (default on)
	SettingCalendarMinPopularity = "calendar.releases.min_popularity" // TMDB popularity
)

// DefaultCalendarMinPopularity keeps a month of releases readable: a few dozen titles.
const DefaultCalendarMinPopularity = 10.0

// Settings is what the settings table answers (store.App).
type Settings interface {
	Setting(ctx context.Context, key, def string) string
}

// ReleaseCountries are the countries whose release dates the calendar shows.
func ReleaseCountries(ctx context.Context, st Settings) []string {
	var out []string
	for _, cc := range strings.Split(st.Setting(ctx, SettingReleaseCountries, ""), ",") {
		if cc = strings.TrimSpace(cc); cc != "" {
			out = append(out, cc)
		}
	}
	if len(out) == 0 {
		out = []string{views.LanguageCountry(st.Setting(ctx, SettingLanguage, ""))}
	}
	return out
}

// CalendarReleaseKinds are the kinds of release asked for the calendar ("movie", "tv").
func CalendarReleaseKinds(ctx context.Context, st Settings) []string {
	var out []string
	if st.Setting(ctx, SettingCalendarMovies, "") != "false" {
		out = append(out, "movie")
	}
	if st.Setting(ctx, SettingCalendarTV, "") != "false" {
		out = append(out, "tv")
	}
	return out
}

// CalendarMinPopularity is the TMDB popularity a release needs to be shown.
func CalendarMinPopularity(ctx context.Context, st Settings) float64 {
	if f, err := strconv.ParseFloat(st.Setting(ctx, SettingCalendarMinPopularity, ""), 64); err == nil && f >= 0 {
		return f
	}
	return DefaultCalendarMinPopularity
}

func (s *Server) releaseCountries(ctx context.Context) []string { return ReleaseCountries(ctx, s.App) }

func calendarRange(c *echo.Context) (time.Time, time.Time) {
	today := nowFunc().UTC().Truncate(24 * time.Hour)
	past := int(queryInt(c, "past", 7))
	future := int(queryInt(c, "days", 30))
	return today.AddDate(0, 0, -past), today.AddDate(0, 0, future)
}

func (s *Server) calendarPage(c *echo.Context) error {
	v := s.calendarView(c, false)
	return render(c, http.StatusOK, views.Calendar(s.settingsPage(c, "Calendar"), v))
}

// homeCalendar is the home page's calendar, the same as the Calendar page with its filters,
// reloaded in place by its links.
func (s *Server) homeCalendar(c *echo.Context) error {
	return render(c, http.StatusOK, views.HomeCalendar(s.calendarView(c, true)))
}

// calendarView reads the view and filters asked (month or agenda, library, type) and fills
// the calendar; home is the home page's (its Update button comes back there).
func (s *Server) calendarView(c *echo.Context, home bool) views.CalendarView {
	today := nowFunc().UTC().Truncate(24 * time.Hour)
	v := views.CalendarView{Today: today, Agenda: c.QueryParam("view") == "agenda"}
	v.LibraryOnly, v.Type = c.QueryParam("show") == "library", calendarType(c)
	var from, to time.Time
	label := ""
	if v.Agenda {
		from, to = calendarRange(c)
		label = from.Format("2 Jan") + " – " + to.Format("2 Jan 2006")
	} else {
		v.Month = time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, time.UTC)
		if m, err := time.Parse("2006-01", c.QueryParam("month")); err == nil {
			v.Month = m
		}
		// The grid shows whole weeks around the month.
		from, to, label = v.Month.AddDate(0, 0, -7), v.Month.AddDate(0, 1, 7), v.Month.Format("January 2006")
	}
	v.Entries = s.calendar(c.Request().Context(), from, to, !v.LibraryOnly, v.Type)
	v.Home = home
	back := "/calendar"
	if q := c.Request().URL.RawQuery; q != "" {
		back += "?" + q
	}
	if home {
		back = "/"
	}
	s.calendarControls(c, &v, back, from, to, label)
	return v
}

func (s *Server) apiCalendar(c *echo.Context) error {
	from, to := calendarRange(c)
	out := []map[string]any{}
	for _, e := range s.calendar(c.Request().Context(), from, to, c.QueryParam("show") != "library", calendarType(c)) {
		out = append(out, map[string]any{"date": e.Date.Format("2006-01-02"), "title": e.Title, "what": e.What, "has_file": e.HasFile, "type": e.Release, "country": e.Country, "in_library": !e.NotInLibrary})
	}
	return c.JSON(http.StatusOK, out)
}

func icsEscape(s string) string {
	return strings.NewReplacer(`\`, `\\`, ";", `\;`, ",", `\,`, "\r\n", `\n`, "\n", `\n`, "\r", `\n`).Replace(s)
}

// calendarICS serves the calendar as iCalendar for phone and desktop calendars:
// /api/v1/calendar.ics?apikey=<token>.
func (s *Server) calendarICS(c *echo.Context) error {
	from, to := calendarRange(c)
	var b strings.Builder
	b.WriteString("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//arrgo//calendar//EN\r\nCALSCALE:GREGORIAN\r\nX-WR-CALNAME:arrgo\r\n")
	stamp := nowFunc().UTC().Format("20060102T150405Z")
	for _, e := range s.calendar(c.Request().Context(), from, to, c.QueryParam("show") != "library", calendarType(c)) {
		fmt.Fprintf(&b, "BEGIN:VEVENT\r\nUID:%s@arrgo\r\nDTSTAMP:%s\r\nDTSTART;VALUE=DATE:%s\r\nDTEND;VALUE=DATE:%s\r\nSUMMARY:%s\r\nDESCRIPTION:%s\r\nEND:VEVENT\r\n",
			e.UID, stamp, e.Date.Format("20060102"), e.Date.AddDate(0, 0, 1).Format("20060102"), icsEscape(e.Title+e.FlagSuffix()), icsEscape(e.What))
	}
	b.WriteString("END:VCALENDAR\r\n")
	return c.Blob(http.StatusOK, "text/calendar; charset=utf-8", []byte(b.String()))
}
