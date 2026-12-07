package app

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/store"
)

func TestAddSeriesFromTheWeb(t *testing.T) {
	tmdb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/search/tv":
			io.WriteString(w, `{"results":[{"id":70523,"name":"Dark","first_air_date":"2017-12-01"}]}`)
		case "/tv/70523":
			io.WriteString(w, `{"id":70523,"name":"Dark","first_air_date":"2017-12-01","external_ids":{"tvdb_id":334824},
				"seasons":[{"season_number":1,"episode_count":2},{"season_number":2,"episode_count":1}]}`)
		case "/tv/70523/season/1":
			io.WriteString(w, `{"episodes":[{"season_number":1,"episode_number":1,"name":"Secrets","air_date":"2017-12-01"},
				{"season_number":1,"episode_number":2,"name":"Lies","air_date":"2017-12-01"}]}`)
		case "/tv/70523/season/2":
			io.WriteString(w, `{"episodes":[{"season_number":2,"episode_number":1,"name":"Beginnings","air_date":"2019-06-21"}]}`)
		default:
			w.WriteHeader(404)
		}
	}))
	defer tmdb.Close()
	cfg := testConfig(t)
	cfg.TMDB.URL, cfg.TMDB.APIKey = tmdb.URL, "k"
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a, err := New(ctx, cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), "test")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	srv := httptest.NewServer(a.Web)
	defer srv.Close()
	jar, _ := cookiejar.New(nil)
	w := &webClient{t: t, base: srv.URL, c: &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	w.setup()
	_, loc, _ := w.post("/tv/add", url.Values{"key": {"tmdb:70523"}, "monitored": {"on"}, "monitor": {"first_season"}, "series_type": {"standard"}})
	if !strings.HasPrefix(loc, "/tv/") {
		t.Fatalf("add redirected to %q", loc)
	}
	sr, err := a.Repo.EntityByProviderID(ctx, core.KindTV, "tvdb", "334824")
	if err != nil || sr.Path != "Dark (2017) {tvdb-334824}" {
		t.Fatalf("series %+v %v", sr, err)
	}
	eps, _ := a.Repo.Entities(ctx, store.EntityFilter{ParentID: sr.ID})
	mon := map[int]bool{}
	for _, e := range eps {
		mon[e.Season*100+e.Episode] = e.Monitored
	}
	if len(eps) != 3 || !mon[101] || !mon[102] || mon[201] {
		t.Fatalf("first_season monitoring: %v", mon)
	}
	// Wanted jobs for the monitored episodes only.
	wanted, _ := a.Repo.Jobs(ctx, 0, core.StateWanted)
	if len(wanted) != 2 {
		t.Fatalf("wanted jobs %d", len(wanted))
	}
	w.post(loc+"/season/2/monitor", url.Values{"on": {"true"}})
	if wanted, _ = a.Repo.Jobs(ctx, 0, core.StateWanted); len(wanted) != 3 {
		t.Fatalf("after monitoring season 2: %d jobs", len(wanted))
	}
	// Available shows the episode, with its title, instead of the series name.
	a.Index.UpsertParsed(ctx, []core.Item{{SourceID: 1, GUID: "d102", Title: "Dark.S01E02.1080p.WEB-DL.x264-GRP", Ref: "magnet:?d",
		Parsed: core.Parsed{Kind: core.KindTV, Title: "Dark", Season: 1, Episode: 2, Episodes: []int{2}}}}, 1)
	if resp, err := w.c.Get(srv.URL + "/available"); err != nil {
		t.Fatal(err)
	} else {
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if !strings.Contains(string(b), "S01E02 · Lies") {
			t.Fatalf("available episode: %s", b)
		}
	}
	resp, err := w.c.Get(srv.URL + loc)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(b), "Secrets") || !strings.Contains(string(b), "Season 2") || !strings.Contains(string(b), "0 of 3 episodes") {
		t.Fatalf("series page: %s", b)
	}
}
