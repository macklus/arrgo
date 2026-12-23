package web

import (
	"context"
	"fmt"
	"net/http"
	"sort"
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

// calendar lists episodes airing and movies released between from and to.
func (s *Server) calendar(ctx context.Context, from, to time.Time) []views.CalendarEntry {
	var out []views.CalendarEntry
	in := func(d string) (time.Time, bool) {
		t, err := time.Parse("2006-01-02", d)
		return t, err == nil && !t.Before(from) && !t.After(to)
	}
	countries := s.releaseCountries(ctx)
	movies, _ := s.App.Entities(ctx, store.EntityFilter{Kind: core.KindMovie, ParentID: -1})
	for _, m := range movies {
		movie := func(d time.Time, what, uid, country string) views.CalendarEntry {
			return views.CalendarEntry{Date: d, Title: views.EntityTitle(m), What: what, URL: entityURL(m),
				HasFile: s.App.HasFile(ctx, m.ID), UID: uid, Kind: string(m.Kind), Image: m.ImageRefs["poster"], Country: country}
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
					out = append(out, movie(d, releaseWhat[kd[0]], fmt.Sprintf("arrgo-%d-%s-%s", m.ID, kd[0], strings.ToLower(cc)), flag))
				}
			}
		}
		if known {
			continue
		}
		for _, key := range []string{"release_date", "digital_release"} {
			if d, ok := in(m.Extra[key]); ok {
				out = append(out, movie(d, strings.ReplaceAll(key, "_", " "), fmt.Sprintf("arrgo-%d-%s", m.ID, key), ""))
			}
		}
	}
	series, _ := s.App.Entities(ctx, store.EntityFilter{Kind: core.KindTV, ParentID: -1})
	for _, sr := range series {
		eps, _ := s.App.Entities(ctx, store.EntityFilter{ParentID: sr.ID})
		for _, ep := range eps {
			if d, ok := in(ep.Extra["air_date"]); ok {
				out = append(out, views.CalendarEntry{Date: d, Title: views.ChildTitle(sr, ep), What: "airs", URL: entityURL(sr),
					HasFile: s.App.HasFile(ctx, ep.ID), Monitored: ep.Monitored, UID: fmt.Sprintf("arrgo-%d", ep.ID),
					Kind: string(sr.Kind), Image: sr.ImageRefs["poster"]})
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Date.Before(out[j].Date) })
	return out
}

// calendarRefresh fetches the dates the calendar may still miss, in the background, and goes
// back to the page it was asked from (the calendar or the home page).
func (s *Server) calendarRefresh(c *echo.Context) error {
	back := c.FormValue("back")
	if back != "/" && !strings.HasPrefix(back, "/calendar") || strings.Contains(back, "//") {
		back = "/calendar"
	}
	if s.B == nil || s.B.RefreshCalendar == nil {
		return s.redirect(c, back, "Updating the calendar is not available.")
	}
	if s.B.CalendarRefreshing != nil && s.B.CalendarRefreshing() {
		return s.redirect(c, back, "The calendar is already being updated.")
	}
	go s.B.RefreshCalendar(context.WithoutCancel(c.Request().Context()))
	s.Log.Info("calendar refresh asked", "by", currentUser(c).Username)
	return s.redirect(c, back, "Updating the calendar in the background: new episodes and release dates show up in a few minutes.")
}

// calendarControls fills what the refresh button needs.
func (s *Server) calendarControls(c *echo.Context, v *views.CalendarView, back string) {
	p := s.page(c, "")
	v.CSRF, v.CanRefresh, v.Back = p.CSRF, p.Can("user") && s.B != nil && s.B.RefreshCalendar != nil, back
	v.Refreshing = s.B != nil && s.B.CalendarRefreshing != nil && s.B.CalendarRefreshing()
}

// releaseWhat names the kinds of movie release in the calendar.
var releaseWhat = map[string]string{"theatrical": "in cinemas", "digital": "digital", "physical": "DVD / Blu-ray"}

// SettingReleaseCountries are the countries whose release dates the calendar shows, comma
// separated ("" = the country of the library language).
const SettingReleaseCountries = "calendar.countries"

// releaseCountries are the countries whose release dates the calendar shows.
func (s *Server) releaseCountries(ctx context.Context) []string {
	var out []string
	for _, cc := range strings.Split(s.App.Setting(ctx, SettingReleaseCountries, ""), ",") {
		if cc = strings.TrimSpace(cc); cc != "" {
			out = append(out, cc)
		}
	}
	if len(out) == 0 {
		out = []string{views.LanguageCountry(s.App.Setting(ctx, SettingLanguage, ""))}
	}
	return out
}

func calendarRange(c *echo.Context) (time.Time, time.Time) {
	today := nowFunc().UTC().Truncate(24 * time.Hour)
	past := int(queryInt(c, "past", 7))
	future := int(queryInt(c, "days", 30))
	return today.AddDate(0, 0, -past), today.AddDate(0, 0, future)
}

func (s *Server) calendarPage(c *echo.Context) error {
	today := nowFunc().UTC().Truncate(24 * time.Hour)
	v := views.CalendarView{Today: today, Agenda: c.QueryParam("view") == "agenda"}
	if v.Agenda {
		from, to := calendarRange(c)
		v.Entries = s.calendar(c.Request().Context(), from, to)
	} else {
		v.Month = time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, time.UTC)
		if m, err := time.Parse("2006-01", c.QueryParam("month")); err == nil {
			v.Month = m
		}
		// The grid shows whole weeks around the month.
		v.Entries = s.calendar(c.Request().Context(), v.Month.AddDate(0, 0, -7), v.Month.AddDate(0, 1, 7))
	}
	back := "/calendar"
	if q := c.Request().URL.RawQuery; q != "" {
		back += "?" + q
	}
	s.calendarControls(c, &v, back)
	return render(c, http.StatusOK, views.Calendar(s.settingsPage(c, "Calendar"), v))
}

func (s *Server) apiCalendar(c *echo.Context) error {
	from, to := calendarRange(c)
	out := []map[string]any{}
	for _, e := range s.calendar(c.Request().Context(), from, to) {
		out = append(out, map[string]any{"date": e.Date.Format("2006-01-02"), "title": e.Title, "what": e.What, "has_file": e.HasFile, "country": e.Country})
	}
	return c.JSON(http.StatusOK, out)
}

func icsEscape(s string) string {
	return strings.NewReplacer(`\`, `\\`, ";", `\;`, ",", `\,`, "\n", `\n`).Replace(s)
}

// calendarICS serves the calendar as iCalendar for phone and desktop calendars:
// /api/v1/calendar.ics?apikey=<token>.
func (s *Server) calendarICS(c *echo.Context) error {
	from, to := calendarRange(c)
	var b strings.Builder
	b.WriteString("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//arrgo//calendar//EN\r\nCALSCALE:GREGORIAN\r\nX-WR-CALNAME:arrgo\r\n")
	stamp := nowFunc().UTC().Format("20060102T150405Z")
	for _, e := range s.calendar(c.Request().Context(), from, to) {
		fmt.Fprintf(&b, "BEGIN:VEVENT\r\nUID:%s@arrgo\r\nDTSTAMP:%s\r\nDTSTART;VALUE=DATE:%s\r\nDTEND;VALUE=DATE:%s\r\nSUMMARY:%s\r\nDESCRIPTION:%s\r\nEND:VEVENT\r\n",
			e.UID, stamp, e.Date.Format("20060102"), e.Date.AddDate(0, 0, 1).Format("20060102"), icsEscape(e.Title+e.FlagSuffix()), icsEscape(e.What))
	}
	b.WriteString("END:VCALENDAR\r\n")
	return c.Blob(http.StatusOK, "text/calendar; charset=utf-8", []byte(b.String()))
}
