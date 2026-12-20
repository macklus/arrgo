package app

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/kit/auth"
	"github.com/macklus/arrgo/internal/media/parse"
)

func TestExtras(t *testing.T) {
	tmdb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/list/42":
			io.WriteString(w, `{"items":[{"id":603,"title":"The Matrix","release_date":"1999-03-30","media_type":"movie"}]}`)
		case "/movie/603":
			io.WriteString(w, `{"id":603,"title":"The Matrix","release_date":"1999-03-30"}`)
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
	h, _ := auth.HashPassword("admin password")
	uid, _ := a.Repo.CreateUser(ctx, "admin", h, "admin")
	tok, hash, _ := auth.NewAPIToken()
	a.Repo.CreateToken(ctx, uid, "cal", hash)
	srv := httptest.NewServer(a.Web)
	defer srv.Close()
	w := login(t, srv.URL, "admin", "admin password")
	apiGet := func(path string) (int, string) {
		resp, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}

	// Calendar and iCal: an episode airing in three days.
	soon := time.Now().UTC().AddDate(0, 0, 3).Format("2006-01-02")
	show := core.Entity{Kind: core.KindTV, Title: "Severance", Year: 2022, Monitored: true, Extra: map[string]string{},
		Children: []core.Entity{{Season: 2, Episode: 1, Title: "Hello, Ms. Cobel", Monitored: true, Extra: map[string]string{"air_date": soon}}}}
	if _, err := a.Engine.Add(ctx, show, false); err != nil {
		t.Fatal(err)
	}
	if p := w.page("/calendar?view=agenda"); !strings.Contains(p, "Severance S02E01") {
		t.Fatalf("calendar: %s", p)
	}
	if code, _ := apiGet("/api/v1/calendar.ics"); code != http.StatusUnauthorized {
		t.Fatal("iCal needs a token")
	}
	code, ics := apiGet("/api/v1/calendar.ics?apikey=" + tok)
	if code != 200 || !strings.Contains(ics, "BEGIN:VCALENDAR") || !strings.Contains(ics, "SUMMARY:Severance S02E01 - Hello\\, Ms. Cobel") ||
		!strings.Contains(ics, "DTSTART;VALUE=DATE:"+strings.ReplaceAll(soon, "-", "")) {
		t.Fatalf("ics %d %s", code, ics)
	}

	// Own Newznab feed: magnets are offered, Telegram items are not.
	for _, it := range []core.Item{
		{SourceID: 1, GUID: "m", Title: "Severance.S02E01.1080p.WEB-DL-GRP", Ref: "magnet:?xt=urn:btih:abcd", Size: 10},
		{SourceID: 2, GUID: "tg", Title: "Severance.S02E01.720p.WEB-DL-TG", Ref: "tg://1/2", Size: 5},
	} {
		it.Parsed, _ = parse.TV(it.Title)
		a.Index.UpsertParsed(ctx, []core.Item{it}, parse.Version)
	}
	if _, caps := apiGet("/api/v1/newznab/api?t=caps&apikey=" + tok); !strings.Contains(caps, "<caps>") {
		t.Fatalf("caps %s", caps)
	}
	_, rss := apiGet("/api/v1/newznab/api?t=search&q=severance&apikey=" + tok)
	if !strings.Contains(rss, "1080p.WEB-DL-GRP") || strings.Contains(rss, "TG</title>") || !strings.Contains(rss, `name="magneturl"`) || !strings.Contains(rss, `value="5000"`) {
		t.Fatalf("newznab rss %s", rss)
	}

	// Tags filter the library.
	heat, _ := a.Engine.Add(ctx, core.Entity{Kind: core.KindMovie, Title: "Heat", Year: 1995, IDs: map[string]string{"tmdb": "949"}}, false)
	w.post("/movies/"+itoa(heat)+"/edit", url.Values{"tags": {"kids, 4k"}})
	if p := w.page("/movies?tag=4k"); !strings.Contains(p, "Heat (1995)") {
		t.Fatalf("tag filter: %s", p)
	}
	if p := w.page("/movies?tag=other"); strings.Contains(p, "Heat (1995)") {
		t.Fatal("other tag")
	}

	// Delete with files (to the recycle bin) and exclusion; import lists then skip it.
	file := filepath.Join(cfg.DataDir, "media", "movies", "Heat (1995) {tmdb-949}", "Heat.mkv")
	os.MkdirAll(filepath.Dir(file), 0o755)
	os.WriteFile(file, []byte("x"), 0o644)
	a.Scanner.ScanAll(ctx)
	w.post("/movies/"+itoa(heat)+"/delete", url.Values{"delete_files": {"on"}, "exclude": {"on"}})
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatal("the file should go to the recycle bin")
	}
	if rec, _ := filepath.Glob(filepath.Join(cfg.DataDir, ".recycle", "*", "Heat.mkv")); len(rec) != 1 {
		t.Fatalf("recycle bin %v", rec)
	}
	if p := w.page("/settings/exclusions"); !strings.Contains(p, "tmdb:949") {
		t.Fatalf("exclusions %s", p)
	}

	// An import list adds what it holds.
	w.post("/settings/lists", url.Values{"type": {"tmdb_list"}, "name": {"faves"}, "enabled": {"on"}, "interval": {"86400"}, "cfg_list_id": {"42"}})
	w.post("/settings/lists/sync", url.Values{})
	if _, err := a.Repo.EntityByProviderID(ctx, core.KindMovie, "tmdb", "603"); err != nil {
		t.Fatal("the import list should add The Matrix")
	}

	// Kodi .nfo is a general setting.
	w.post("/settings/general", url.Values{"write_nfo": {"on"}})
	if !a.Engine.WriteNFO() {
		t.Fatal("write_nfo setting")
	}
}
