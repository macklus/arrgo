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
	"sync"
	"testing"
	"time"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/store"
	"github.com/macklus/arrgo/internal/web"
)

// The calendar update asks TMDB for the releases of the period, also those not in the library:
// popular enough movies released in the chosen countries and episodes of series airing. They
// are shown dimmed with an Add button, hidden by "My library", by the popularity and by kind.
func TestCalendarReleases(t *testing.T) {
	day := func(n int) string { return time.Now().UTC().AddDate(0, 0, n).Format("2006-01-02") }
	var mu sync.Mutex
	var regions, origins []string
	var hold chan struct{} // set: the series' season waits until it is closed
	tmdbSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch r.URL.Path {
		case "/discover/movie":
			mu.Lock()
			regions = append(regions, q.Get("region")+" "+q.Get("with_release_type")+" "+q.Get("language"))
			mu.Unlock()
			io.WriteString(w, `{"page":1,"total_pages":1,"results":[
				{"id":700,"title":"Upcoming","release_date":"2027-01-01","popularity":50},
				{"id":800,"title":"La llegada 2","release_date":"2027-01-01","poster_path":"/a.jpg","popularity":30},
				{"id":900,"title":"Obscure","release_date":"2027-01-01","popularity":2}]}`)
		case "/movie/800/release_dates":
			fmt.Fprintf(w, `{"results":[{"iso_3166_1":"ES","release_dates":[{"type":3,"release_date":"%sT00:00:00.000Z"}]},
				{"iso_3166_1":"US","release_dates":[{"type":3,"release_date":"%sT00:00:00.000Z"}]}]}`, day(5), day(6))
		case "/movie/700/release_dates":
			fmt.Fprintf(w, `{"results":[{"iso_3166_1":"ES","release_dates":[{"type":3,"release_date":"%sT00:00:00.000Z"}]}]}`, day(3))
		case "/discover/tv":
			mu.Lock()
			origins = append(origins, q.Get("with_origin_country"))
			mu.Unlock()
			io.WriteString(w, `{"page":1,"total_pages":1,"results":[{"id":1399,"name":"Show","first_air_date":"2020-01-01","popularity":40}]}`)
		case "/tv/1399":
			fmt.Fprintf(w, `{"id":1399,"seasons":[{"season_number":0,"air_date":"2019-01-01"},{"season_number":1,"air_date":"%s"},{"season_number":2,"air_date":"%s"}]}`, day(-300), day(-3))
		case "/tv/1399/season/2":
			mu.Lock()
			h := hold
			mu.Unlock()
			if h != nil {
				<-h
			}
			fmt.Fprintf(w, `{"episodes":[{"season_number":2,"episode_number":1,"name":"Back","air_date":"%s"},
				{"season_number":2,"episode_number":2,"name":"Again","air_date":"%s"},{"season_number":2,"episode_number":3,"name":"Later","air_date":"%s"}]}`,
				day(-3), day(4), day(60))
		default:
			w.WriteHeader(404)
		}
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
	// Movie 700 is in the library: it is shown once, as the library's.
	a.Repo.SaveEntity(ctx, core.Entity{Kind: core.KindMovie, Title: "Upcoming", Year: 2027, IDs: map[string]string{"tmdb": "700"},
		Extra: map[string]string{"release_date": day(3)}})

	// A release of a country not chosen (left by an earlier choice) is never shown and goes away.
	a.Repo.SaveCalendarReleases(ctx, []store.CalendarRelease{{Kind: "tv", TMDBID: "5", Title: "Goede Tijden", Day: day(2), What: "airs",
		Country: "NL", Season: 1, Episode: 1, Popularity: 99}})
	if p := w.page("/calendar?view=agenda"); strings.Contains(p, "Goede Tijden") {
		t.Fatalf("a country not chosen: %s", p)
	}
	start := func() {
		t.Helper()
		w.post("/calendar/refresh", url.Values{"back": {"/"}, "from": {day(-7)}, "to": {day(30)}, "label": {"Next days"}})
	}
	wait := func() {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
			if _, _, _, running := a.CalendarProgress(); !running {
				return
			}
			if time.Now().After(deadline) {
				t.Fatal("the refresh did not end")
			}
		}
	}
	refresh := func() { t.Helper(); start(); wait() }
	// While the series is still being asked, the movies already show.
	mu.Lock()
	hold = make(chan struct{})
	mu.Unlock()
	start()
	for deadline := time.Now().Add(5 * time.Second); !strings.Contains(w.page("/calendar?view=agenda"), "La llegada 2"); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the movies do not show while the refresh runs")
		}
	}
	mu.Lock()
	close(hold)
	hold = nil
	mu.Unlock()
	wait()
	mu.Lock()
	if len(regions) != 1 || regions[0] != "ES 2|3|4|5 es-ES" || len(origins) != 1 || origins[0] != "ES" {
		t.Fatalf("discover asked %v %v", regions, origins)
	}
	mu.Unlock()
	if n, _ := a.Repo.CalendarReleases(ctx, day(-30), day(60), 0); len(n) != 4 {
		t.Fatalf("stored %+v", n)
	}

	p := w.page("/calendar?view=agenda")
	for _, want := range []string{"La llegada 2 (2027)", `class="notlib"`, `name="key" value="tmdb:800"`, "+ Add", "Show S02E02 - Again", "Show S02E01 - Back", "Not in library"} {
		if !strings.Contains(p, want) {
			i := strings.Index(p, "<tbody>")
			t.Fatalf("agenda misses %q: %s", want, p[i:])
		}
	}
	for _, not := range []string{"Obscure", "Later", `value="tmdb:700"`} {
		if strings.Contains(p, not) {
			t.Fatalf("agenda has %q: %s", not, p)
		}
	}
	if p := w.page("/calendar?view=agenda&show=library"); strings.Contains(p, "La llegada 2") || !strings.Contains(p, "Upcoming") ||
		!strings.Contains(p, `href="/calendar?show=library"`) {
		t.Fatalf("library only: %s", p)
	}
	// The month of its release in Spain (day 3), which is not the current one at the end of a month.
	if p := w.page("/ui/calendar?month=" + day(3)[:7]); !strings.Contains(p, "La llegada 2") {
		t.Fatalf("home calendar: %s", p)
	}
	if p := w.page("/settings/general"); !strings.Contains(p, `name="calendar_movies" checked`) || !strings.Contains(p, `name="calendar_min_popularity" value="10"`) {
		t.Fatalf("general: %s", p)
	}
	// More popular than 35 only, and no series.
	w.post("/settings/general", url.Values{"calendar_movies": {"on"}, "calendar_min_popularity": {"35"}})
	p = w.page("/calendar?view=agenda")
	if strings.Contains(p, "La llegada 2") || strings.Contains(p, "Show S02") {
		t.Fatalf("popularity 35 and no series: %s", p)
	}
	// Back to the default: the series are asked again by the next refresh.
	w.post("/settings/general", url.Values{"calendar_movies": {"on"}, "calendar_tv": {"on"}, "calendar_min_popularity": {"10"}})
	if got := a.Repo.Setting(ctx, web.SettingCalendarMinPopularity, ""); got != "" {
		t.Fatalf("default popularity stored as %q", got)
	}
	refresh()
	if p := w.page("/calendar?view=agenda"); !strings.Contains(p, "La llegada 2") || !strings.Contains(p, "Show S02E02") {
		t.Fatalf("after the second refresh: %s", p)
	}
}

// Choosing other countries forgets the releases of the countries dropped.
func TestCalendarCountriesKept(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a, err := New(ctx, testConfig(t), slog.New(slog.NewTextHandler(io.Discard, nil)), "test")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	srv := httptest.NewServer(a.Web)
	defer srv.Close()
	jar, _ := cookiejar.New(nil)
	w := &webClient{t: t, base: srv.URL, c: &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	w.setup()
	day := time.Now().UTC().Format("2006-01-02")
	var rs []store.CalendarRelease
	for _, cc := range []string{"ES", "US", "FR"} {
		rs = append(rs, store.CalendarRelease{Kind: "movie", TMDBID: cc, Title: cc, Day: day, What: "theatrical", Country: cc, Popularity: 50})
	}
	a.Repo.SaveCalendarReleases(ctx, rs)
	w.post("/settings/general", url.Values{"release_countries": {"ES", "US"}, "calendar_movies": {"on"}})
	got, _ := a.Repo.CalendarReleases(ctx, day, day, 0)
	if len(got) != 2 || got[0].Country == "FR" || got[1].Country == "FR" {
		t.Fatalf("kept %+v", got)
	}
}
