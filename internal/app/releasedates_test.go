package app

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/kit/auth"
	"github.com/macklus/arrgo/internal/web"
)

// Release dates by country: the daily refresh stores them, the calendar shows those of the
// library language's country, and with more countries ticked each date carries its flag.
func TestReleaseDatesByCountry(t *testing.T) {
	day := func(n int) string { return time.Now().UTC().AddDate(0, 0, n).Format("2006-01-02") }
	calls := 0
	var hold chan struct{} // set: the next answer waits until it is closed
	tmdbSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/movie/700/release_dates" {
			w.WriteHeader(404)
			return
		}
		if h := hold; h != nil {
			<-h
		}
		calls++
		fmt.Fprintf(w, `{"id":700,"results":[
			{"iso_3166_1":"ES","release_dates":[{"type":3,"release_date":"%sT00:00:00.000Z"},{"type":4,"release_date":"%sT00:00:00.000Z"}]},
			{"iso_3166_1":"US","release_dates":[{"type":1,"release_date":"%sT00:00:00.000Z"},{"type":2,"release_date":"%sT00:00:00.000Z"},{"type":5,"release_date":"%sT00:00:00.000Z"}]}]}`,
			day(3), day(20), day(-30), day(2), day(12))
	}))
	defer tmdbSrv.Close()
	cfg := testConfig(t)
	cfg.TMDB.URL, cfg.TMDB.APIKey = tmdbSrv.URL, "k"
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a, err := New(ctx, cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), "test")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	releaseDatesPause = 0
	srv := httptest.NewServer(a.Web)
	defer srv.Close()
	jar, _ := cookiejar.New(nil)
	w := &webClient{t: t, base: srv.URL, c: &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	w.setup()
	a.Repo.SetSetting(ctx, web.SettingLanguage, "es-ES")

	id, err := a.Repo.SaveEntity(ctx, core.Entity{Kind: core.KindMovie, Title: "Upcoming", Year: 2027, IDs: map[string]string{"tmdb": "700"},
		Extra: map[string]string{"release_date": day(2)}})
	if err != nil {
		t.Fatal(err)
	}
	// An old movie that already has its dates is not asked again.
	a.Repo.SaveEntity(ctx, core.Entity{Kind: core.KindMovie, Title: "Old", Year: 1999, IDs: map[string]string{"tmdb": "603"},
		Extra: map[string]string{"release_date": "1999-03-30", core.ExtraReleaseDates: `{"US":{"theatrical":"1999-03-31"}}`}})
	// Before the refresh: the provider's own date.
	if p := w.page("/calendar?view=agenda"); !strings.Contains(p, "Upcoming") || !strings.Contains(p, "release date") {
		t.Fatalf("before refresh: %s", p)
	}
	a.refreshReleaseDates(ctx)
	if calls != 1 {
		t.Fatalf("TMDB asked %d times", calls)
	}
	m, _ := a.Repo.Entity(ctx, id)
	rd := core.ParseReleaseDates(m.Extra[core.ExtraReleaseDates])
	if rd["ES"].Theatrical != day(3) || rd["ES"].Digital != day(20) || rd["US"].Theatrical != day(2) || rd["US"].Physical != day(12) {
		t.Fatalf("release dates %+v", rd)
	}

	// Spain only (the library language): no flags, no US dates.
	p := w.page("/calendar?view=agenda")
	if !strings.Contains(p, "<small>in cinemas</small>") || !strings.Contains(p, "<small>digital</small>") || strings.Contains(p, "<small>DVD / Blu-ray</small>") || strings.Contains(p, `class="cflag"`) {
		t.Fatalf("Spain only: %s", p)
	}
	if p := w.page("/settings/general"); !strings.Contains(p, `name="release_countries" value="ES" checked`) {
		t.Fatalf("general: %s", p)
	}
	// Spain and the US: every date with its flag.
	w.post("/settings/general", url.Values{"release_countries": {"US", "ES"}})
	if got := a.Repo.Setting(ctx, web.SettingReleaseCountries, ""); got != "ES,US" {
		t.Fatalf("countries %q", got)
	}
	p = w.page("/calendar?view=agenda")
	if strings.Count(p, `class="cflag"`) != 4 || !strings.Contains(p, `title="United States"`) || !strings.Contains(p, "<small>DVD / Blu-ray</small>") || !strings.Contains(p, "\U0001F1EA\U0001F1F8") {
		t.Fatalf("Spain and US: %s", p)
	}
	// The type filter: discs only, kept by the library switch and the views.
	p = w.page("/calendar?view=agenda&type=physical")
	if strings.Count(p, `class="cflag"`) != 1 || !strings.Contains(p, "<small>DVD / Blu-ray</small>") || strings.Contains(p, "<small>in cinemas</small>") ||
		strings.Contains(p, "<small>digital</small>") || !strings.Contains(p, `href="/calendar?view=agenda&amp;type=physical" title="Movies released on disc" aria-current="page"`) ||
		!strings.Contains(p, `href="/calendar?view=agenda&amp;show=library&amp;type=physical"`) || !strings.Contains(p, `href="/calendar?type=physical"`) {
		t.Fatalf("discs only: %s", p)
	}
	if p := w.page("/calendar?view=agenda&type=tv"); strings.Contains(p, "Upcoming") || !strings.Contains(p, "Nothing in these dates.") {
		t.Fatalf("episodes only: %s", p)
	}
	if p := w.page("/calendar?view=agenda&type=bogus"); strings.Count(p, `class="cflag"`) != 4 {
		t.Fatalf("unknown type: %s", p)
	}
	admin, _ := a.Repo.UserByName(ctx, "admin")
	tok, hash, _ := auth.NewAPIToken()
	a.Repo.CreateToken(ctx, admin.ID, "cal", hash)
	resp, err := http.Get(srv.URL + "/api/v1/calendar.ics?apikey=" + tok)
	if err != nil {
		t.Fatal(err)
	}
	ics, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(ics), "SUMMARY:Upcoming (2027) \U0001F1FA\U0001F1F8") {
		t.Fatalf("ics: %s", ics)
	}
	resp, err = http.Get(srv.URL + "/api/v1/calendar.ics?type=theatrical&apikey=" + tok)
	if err != nil {
		t.Fatal(err)
	}
	ics, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if strings.Count(string(ics), "BEGIN:VEVENT") != 2 || strings.Contains(string(ics), "DESCRIPTION:digital") {
		t.Fatalf("ics, cinemas only: %s", ics)
	}
	// The Update button, on the calendar and the home page, asks again for the period shown,
	// skipping the cache, and the home page shows it while it runs.
	month := time.Date(time.Now().Year(), time.Now().Month(), 1, 0, 0, 0, 0, time.UTC)
	if p := w.page("/calendar"); !strings.Contains(p, `action="/calendar/refresh"`) || !strings.Contains(p, "Update "+month.Format("January 2006")) ||
		!strings.Contains(p, `name="from" value="`+month.AddDate(0, 0, -7).Format("2006-01-02")+`"`) {
		t.Fatalf("no button on the calendar: %s", p)
	}
	if p := w.page("/ui/dashboard"); !strings.Contains(p, `action="/calendar/refresh"`) || !strings.Contains(p, `name="back" value="/"`) ||
		strings.Contains(p, "Updating the calendar") {
		t.Fatalf("home page before: %s", p)
	}
	before := calls
	hold = make(chan struct{})
	if _, loc, _ := w.post("/calendar/refresh", url.Values{"back": {"/"}, "from": {day(-7)}, "to": {day(30)}, "label": {"Next days"}}); loc != "/" {
		t.Fatalf("refresh goes to %q", loc)
	}
	if p := w.page("/ui/indexing"); !strings.Contains(p, "Updating the calendar") || !strings.Contains(p, "Next days") {
		t.Fatalf("home page while it runs: %s", p)
	}
	w.post("/calendar/refresh", url.Values{"from": {day(-7)}, "to": {day(30)}, "label": {"Other"}})
	if label, _, total, _ := a.CalendarProgress(); label != "Next days" || total != 1 {
		t.Fatalf("a second refresh started: %q %d", label, total)
	}
	close(hold)
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if _, _, _, running := a.CalendarProgress(); !running {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the refresh did not end")
		}
	}
	hold = nil
	if calls != before+1 {
		t.Fatalf("the cached answer was used: %d calls", calls-before)
	}
	if p := w.page("/ui/indexing"); strings.Contains(p, "Updating the calendar") {
		t.Fatalf("home page after: %s", p)
	}
	// A period that is not one is refused; a foreign back address is not followed.
	if _, loc, _ := w.post("/calendar/refresh", url.Values{"back": {"https://elsewhere"}, "from": {day(0)}, "to": {day(200)}}); loc != "/calendar" {
		t.Fatalf("refresh goes to %q", loc)
	}
	if _, _, _, running := a.CalendarProgress(); running {
		t.Fatal("a refresh of 200 days started")
	}
	// Only Spain ticked again: back to the default, which follows the library language.
	w.post("/settings/general", url.Values{"release_countries": {"ES"}})
	if got := a.Repo.Setting(ctx, web.SettingReleaseCountries, ""); got != "" {
		t.Fatalf("countries %q", got)
	}
}
