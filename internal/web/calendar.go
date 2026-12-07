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

func (s *Server) calendarRoutes(viewer *echo.Group, api *echo.Group) {
	viewer.GET("/calendar", s.calendarPage)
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
	movies, _ := s.App.Entities(ctx, store.EntityFilter{Kind: core.KindMovie, ParentID: -1})
	for _, m := range movies {
		for _, key := range []string{"release_date", "digital_release"} {
			if d, ok := in(m.Extra[key]); ok {
				out = append(out, views.CalendarEntry{Date: d, Title: views.EntityTitle(m), What: strings.ReplaceAll(key, "_", " "),
					URL: entityURL(m), HasFile: s.App.HasFile(ctx, m.ID), UID: fmt.Sprintf("arrgo-%d-%s", m.ID, key),
					Kind: string(m.Kind), Image: m.ImageRefs["poster"]})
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
	return render(c, http.StatusOK, views.Calendar(s.settingsPage(c, "Calendar"), v))
}

func (s *Server) apiCalendar(c *echo.Context) error {
	from, to := calendarRange(c)
	out := []map[string]any{}
	for _, e := range s.calendar(c.Request().Context(), from, to) {
		out = append(out, map[string]any{"date": e.Date.Format("2006-01-02"), "title": e.Title, "what": e.What, "has_file": e.HasFile})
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
			e.UID, stamp, e.Date.Format("20060102"), e.Date.AddDate(0, 0, 1).Format("20060102"), icsEscape(e.Title), icsEscape(e.What))
	}
	b.WriteString("END:VCALENDAR\r\n")
	return c.Blob(http.StatusOK, "text/calendar; charset=utf-8", []byte(b.String()))
}
