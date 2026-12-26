package app

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/media/naming"
)

// The setup's last step and Settings → Root folders show each kind's variables and where a
// new item goes, refuse a broken pattern and store a good one, which new items then follow.
func TestNamingPatterns(t *testing.T) {
	cfg := testConfig(t)
	movies := filepath.Join(cfg.DataDir, "media", "movies")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a, err := New(ctx, cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), "test")
	if err != nil {
		t.Fatal(err)
	}
	a.Start(ctx)
	srv := httptest.NewServer(a.Web)
	defer srv.Close()
	jar, _ := cookiejar.New(nil)
	w := &webClient{t: t, base: srv.URL, c: &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	tok := w.csrf("/setup")
	for _, step := range []struct {
		path string
		form url.Values
	}{
		{"/setup", url.Values{"require_login": {"on"}, "username": {"admin"}, "password": {"admin password"}, "confirm": {"admin password"}}},
		{"/setup/language", url.Values{"language": {""}, "force_language": {"new"}}},
		{"/setup/github", url.Values{"skip": {"1"}}},
		{"/setup/catalogs", url.Values{"skip": {"1"}}},
	} {
		step.form.Set("_csrf", tok)
		resp, err := w.c.PostForm(srv.URL+step.path, step.form)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
	}
	page := w.page("/setup/library")
	for _, want := range []string{`name="naming_movie"`, `placeholder="{title} ({year}) {id_tag}/{title} ({year}) [{quality}]"`,
		`data-naming-insert="{collection}"`, `data-naming-insert="{episode_code}"`, `data-naming-insert="{series}"`,
		movies + "/Dune - Part Two (2024) {tmdb-693134}/Dune - Part Two (2024) [WEBDL-1080p].mkv"} {
		if !strings.Contains(page, want) {
			t.Fatalf("setup misses %q: %s", want, page)
		}
	}
	// The preview while typing, from the root folder typed above.
	if code, _, body := w.get("/setup/naming?kind=book&naming_book=" + url.QueryEscape("{author}/{series}/{title}") + "&path_book=/srv/books"); code != 200 ||
		!strings.Contains(body, "/srv/books/Brandon Sanderson/Mistborn/The Final Empire.epub") {
		t.Fatalf("preview: %d %s", code, body)
	}
	if _, _, body := w.get("/setup/naming?kind=movie&naming_movie=" + url.QueryEscape("{year}/{titel}")); !strings.Contains(body, "unknown variable {titel}") {
		t.Fatalf("bad preview: %s", body)
	}
	// A broken pattern keeps the step; a good one is stored.
	form := url.Values{"_csrf": {tok}, "path_movie": {movies}, "naming_movie": {"{year}"}}
	resp, err := w.c.PostForm(srv.URL+"/setup/library", form)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(b), "so that no two movies share a name") {
		t.Fatalf("bad pattern: %d %s", resp.StatusCode, b)
	}
	form.Set("naming_movie", "{year}/{title}")
	form.Set("naming_book", "{author}/{series}/{title}")
	resp, err = w.c.PostForm(srv.URL+"/setup/library", form)
	if err != nil || resp.Header.Get("Location") != "/" {
		t.Fatalf("finish: %v %v", resp, err)
	}
	resp.Body.Close()
	if got := a.Repo.Setting(ctx, naming.SettingKey(core.KindMovie), ""); got != "{year}/{title}" {
		t.Fatalf("movie pattern %q", got)
	}
	if got := a.Repo.Setting(ctx, naming.SettingKey(core.KindTV), ""); got != "" {
		t.Fatalf("tv pattern stored as %q", got)
	}
	// New items follow it.
	id, err := a.Engine.Add(ctx, core.Entity{Kind: core.KindMovie, Title: "Arrival", Year: 2016}, false)
	if err != nil {
		t.Fatal(err)
	}
	if e, _ := a.Repo.Entity(ctx, id); e.Path != "2016" {
		t.Fatalf("new movie's folder %q", e.Path)
	}

	// Settings → Root folders.
	page = w.page("/settings/roots")
	if !strings.Contains(page, `value="{year}/{title}"`) || !strings.Contains(page, movies+"/2024/Dune - Part Two.mkv") || !strings.Contains(page, `id="naming"`) {
		t.Fatalf("roots page: %s", page)
	}
	if code, _, body := w.post("/settings/naming", url.Values{"naming_movie": {"{year}/{title}"}, "naming_tv": {"{title}/{episode_title}"}}); code != http.StatusUnprocessableEntity ||
		!strings.Contains(body, "so that no two episodes share a name") || !strings.Contains(body, "nothing was saved") {
		t.Fatalf("bad save: %d %s", code, body)
	}
	if code, loc, _ := w.post("/settings/naming", url.Values{"naming_tv": {"{title}/Season {season}/{episode:00} - {episode_title}"}}); code != http.StatusSeeOther || loc != "/settings/roots#naming" {
		t.Fatalf("save: %d %q", code, loc)
	}
	if got := a.Repo.Setting(ctx, naming.SettingKey(core.KindTV), ""); got != "{title}/Season {season}/{episode:00} - {episode_title}" {
		t.Fatalf("tv pattern %q", got)
	}
	if got := a.Repo.Setting(ctx, naming.SettingKey(core.KindMovie), ""); got != "" {
		t.Fatalf("emptied movie pattern kept as %q", got)
	}
	if code, _, body := w.get("/settings/naming/preview?kind=tv&naming_tv=" + url.QueryEscape("{title}/S{season:00}/{episode_code}") + "&path_tv=/tv"); code != 200 || !strings.Contains(body, "/tv/The Office/S02/S02E05.mkv") {
		t.Fatalf("settings preview: %d %s", code, body)
	}
	// Once the setup is over its preview is gone.
	if code, _, _ := w.get("/setup/naming?kind=movie"); code != http.StatusNotFound {
		t.Fatalf("setup preview after the setup: %d", code)
	}
}
