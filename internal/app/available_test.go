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
	"github.com/macklus/arrgo/internal/media/parse"
	"github.com/macklus/arrgo/internal/store"
)

// From the Available page: download one identified episode (its series is added without
// monitoring the rest), then mark the whole series for download.
func TestAvailableDownloadAndWholeSeries(t *testing.T) {
	tmdb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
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
	fakes := newFakes(t, cfg.DataDir)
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
	w.post("/settings/clients", url.Values{"type": {"qbittorrent"}, "name": {"qbit"}, "enabled": {"on"}, "cfg_url": {fakes.qbit.URL}})

	// Two indexed releases, identified as Dark; one not identified.
	var items []core.Item
	for i, title := range []string{"Dark.S01E02.1080p.WEB-DL.x264-GRP", "Unknown.Show.S01E01.720p.HDTV-X"} {
		p, _ := parse.TV(title)
		items = append(items, core.Item{SourceID: 1, GUID: fmt.Sprint("g", i), Title: title, PublishedAt: time.Now(),
			Ref: core.SourceRef("magnet:?xt=urn:btih:" + strings.Repeat(fmt.Sprint(i), 40) + "&dn=" + title), Parsed: p})
	}
	if _, err := a.Index.UpsertParsed(ctx, items, parse.Version); err != nil {
		t.Fatal(err)
	}
	if err := a.Index.SaveIdents(ctx, []store.Ident{{Subject: store.Subject(items[0].Parsed), Kind: core.KindTV, Status: store.IdentMatched,
		Key: "tmdb:70523", IDs: map[string]string{"tmdb": "70523"}, Title: "Dark", Year: 2017, At: time.Now()}}); err != nil {
		t.Fatal(err)
	}
	page := w.page("/available")
	if strings.Count(page, `aria-label="Download this release"`) != 1 || strings.Count(page, `aria-label="Download the whole series"`) != 1 ||
		!strings.Contains(page, `href="/search?kind=tv&amp;q=Unknown`) || !strings.Contains(page, ">Dark (2017)</a>") || !strings.Contains(page, `<td data-label="Type">Series</td>`) {
		t.Fatalf("available actions: %s", page)
	}
	rows, _ := a.Index.Browse(ctx, store.ItemFilter{Limit: 10})
	ids := map[string]int64{}
	for _, r := range rows {
		ids[r.Title] = r.ID
	}

	// Download the episode: Dark is added (only that episode wanted) and the release grabbed.
	code, loc, body := w.post(fmt.Sprintf("/available/%d/download", ids[items[0].Title]), url.Values{})
	if code != http.StatusSeeOther || !strings.HasPrefix(loc, "/tv/") {
		t.Fatalf("download: %d %q %s", code, loc, body)
	}
	sr, err := a.Repo.EntityByProviderID(ctx, core.KindTV, "tmdb", "70523")
	if err != nil {
		t.Fatal(err)
	}
	fakes.mu.Lock()
	grabbed := append([]string{}, fakes.added...)
	fakes.mu.Unlock()
	if len(grabbed) != 1 || grabbed[0] != items[0].Title {
		t.Fatalf("grabbed %v", grabbed)
	}
	eps, _ := a.Repo.Entities(ctx, store.EntityFilter{ParentID: sr.ID})
	for _, ep := range eps {
		if ep.Monitored {
			t.Fatalf("the rest of the series is not monitored: %+v", ep)
		}
		if jobs, _ := a.Repo.JobsForEntity(ctx, ep.ID); (ep.Season == 1 && ep.Episode == 2) != (len(jobs) > 0) {
			t.Fatalf("jobs of S%02dE%02d: %d", ep.Season, ep.Episode, len(jobs))
		}
	}

	// The whole series: every episode monitored.
	if code, _, body := w.post(fmt.Sprintf("/available/%d/series", ids[items[0].Title]), url.Values{}); code != http.StatusSeeOther {
		t.Fatalf("whole series: %d %s", code, body)
	}
	eps, _ = a.Repo.Entities(ctx, store.EntityFilter{ParentID: sr.ID})
	for _, ep := range eps {
		if !ep.Monitored {
			t.Fatalf("S%02dE%02d not monitored", ep.Season, ep.Episode)
		}
	}
	// Every user may use the buttons, viewers too.
	h, _ := auth.HashPassword("viewer password")
	if _, err := a.Repo.CreateUser(ctx, "vera", h, "viewer"); err != nil {
		t.Fatal(err)
	}
	v := login(t, srv.URL, "vera", "viewer password")
	if p := v.page("/available"); !strings.Contains(p, `aria-label="Download this release"`) {
		t.Fatal("a viewer does not see Download")
	}
	if code, loc, body := v.post(fmt.Sprintf("/available/%d/series", ids[items[0].Title]), url.Values{}); code != http.StatusSeeOther || !strings.HasPrefix(loc, "/tv/") {
		t.Fatalf("viewer whole series: %d %q %s", code, loc, body)
	}
	// A release not identified cannot be downloaded from here.
	if _, _, body := w.post(fmt.Sprintf("/available/%d/download", ids[items[1].Title]), url.Values{}); strings.Contains(body, "sent to the download client") {
		t.Fatal("an unidentified release was downloaded")
	}
}

// A series with several releases is one line that opens its releases; what the library has
// is green, and the library filter keeps it or leaves it out.
func TestAvailableGroupsAndLibrary(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cfg := testConfig(t)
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

	// The library: Dark with S01E01 on disk (S01E02 missing), and The Matrix on disk.
	root, err := a.Repo.SaveRootFolder(ctx, store.RootFolder{Kind: core.KindTV, Path: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	dark, _ := a.Repo.SaveEntity(ctx, core.Entity{Kind: core.KindTV, Title: "Dark", Year: 2017, IDs: map[string]string{"tmdb": "70523"}})
	e1, _ := a.Repo.SaveEntity(ctx, core.Entity{Kind: core.KindTV, ParentID: dark, Title: "Secrets", Season: 1, Episode: 1})
	a.Repo.SaveEntity(ctx, core.Entity{Kind: core.KindTV, ParentID: dark, Title: "Lies", Season: 1, Episode: 2})
	matrix, _ := a.Repo.SaveEntity(ctx, core.Entity{Kind: core.KindMovie, Title: "The Matrix", Year: 1999, IDs: map[string]string{"tmdb": "603"}})
	for i, e := range []int64{e1, matrix} {
		if _, err := a.Repo.UpsertFile(ctx, store.LibraryFile{RootID: root, RelPath: fmt.Sprint("f", i), Size: 1, MTime: 1, EntityID: e}); err != nil {
			t.Fatal(err)
		}
	}
	// The index: three releases of Dark, The Matrix, and a movie not in the library.
	var items []core.Item
	for i, title := range []string{"Dark.S01E01.1080p.WEB-DL.x264-GRP", "Dark.S01E02.1080p.WEB-DL.x264-GRP", "Dark.S01E02.720p.HDTV.x264-GRP",
		"The.Matrix.1999.1080p.BluRay.x264-GRP", "Heat.1995.1080p.BluRay.x264-GRP", "Gran hermano VIP - S05E01 - Gala 1 [720p h264]"} {
		p, ok := parse.TV(title)
		if !ok || p.Episode == 0 {
			p, _ = parse.Movie(title)
		}
		items = append(items, core.Item{SourceID: 1, GUID: fmt.Sprint("g", i), Title: title, PublishedAt: time.Now(),
			Ref: core.SourceRef("magnet:?xt=urn:btih:" + strings.Repeat(fmt.Sprint(i), 40)), Parsed: p})
	}
	if _, err := a.Index.UpsertParsed(ctx, items, parse.Version); err != nil {
		t.Fatal(err)
	}
	if err := a.Index.SaveIdents(ctx, []store.Ident{
		{Subject: store.Subject(items[0].Parsed), Kind: core.KindTV, Status: store.IdentMatched, Key: "tmdb:70523", Title: "Dark", Year: 2017, At: time.Now()},
		{Subject: store.Subject(items[3].Parsed), Kind: core.KindMovie, Status: store.IdentMatched, Key: "tmdb:603", Title: "The Matrix", Year: 1999, At: time.Now()},
		{Subject: store.Subject(items[5].Parsed), Kind: core.KindTV, Status: store.IdentMatched, Key: "tmdb:1234", Title: "Big Brother VIP", Year: 2005,
			Poster: "https://image.tmdb.org/t/p/w342/gh.jpg", At: time.Now()},
	}); err != nil {
		t.Fatal(err)
	}

	page := w.page("/available")
	if strings.Count(page, `class="gtoggle"`) != 1 || strings.Contains(page, "S01E01") {
		t.Fatalf("Dark is not one line: %s", page)
	}
	// No counts under it, no Main series column; its name opens its page in the library, and
	// The Matrix (not a series) too.
	if strings.Contains(page, "3 releases") || strings.Contains(page, "Main series") || !strings.Contains(page, `href="/tv/`) ||
		!strings.Contains(page, `href="/movies/`) {
		t.Fatalf("Dark's line: %s", page)
	}
	if !strings.Contains(page, `<tr class="ghead inlib">`) || strings.Count(page, `class="inlib"`) != 1 || !strings.Contains(page, ">In library</span>") {
		t.Fatalf("library marks: %s", page)
	}
	// The releases of Dark open under it: S01E01 is on disk (green), S01E02 is not.
	_, _, rows := w.get("/available/group?key=" + url.QueryEscape("k:tmdb:70523"))
	if strings.Count(rows, "<tr") != 3 || strings.Count(rows, `class="inlib gchild"`) != 1 || !strings.Contains(rows, "S01E01 · Secrets") {
		t.Fatalf("group rows: %s", rows)
	}
	// The filters apply inside the group too.
	if _, _, rows := w.get("/available/group?quality=HDTV-720p&key=" + url.QueryEscape("k:tmdb:70523")); strings.Count(rows, "<tr") != 1 {
		t.Fatalf("filtered group rows: %s", rows)
	}
	// A series not in the library: its name opens its add page; the episode is its number
	// and the title in the release name, not the whole release name; a small poster.
	for _, want := range []string{`href="/tv/add?q=Big+Brother+VIP&amp;key=tmdb%3A1234"`, "Big Brother VIP (2005)", "S05E01 · Gala 1",
		"https://image.tmdb.org/t/p/w92/gh.jpg"} {
		if !strings.Contains(page, want) {
			t.Fatalf("series not in the library lacks %q: %s", want, page)
		}
	}
	if strings.Contains(page, ">Gran hermano VIP - S05E01") {
		t.Fatal("the whole release name is shown")
	}
	// In library: Dark and The Matrix; not in library: Heat.
	if p := w.page("/available?library=yes"); !strings.Contains(p, "Dark (2017)") || !strings.Contains(p, "The.Matrix.1999") || strings.Contains(p, "Heat.1995") {
		t.Fatalf("in library: %s", p)
	}
	if p := w.page("/available?library=no"); strings.Contains(p, "Dark (2017)") || strings.Contains(p, "The.Matrix.1999") || !strings.Contains(p, "Heat.1995") {
		t.Fatalf("not in library: %s", p)
	}
}
