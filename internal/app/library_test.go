package app

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/macklus/arrgo/internal/core"
)

func writeFile(t *testing.T, p string, n int) {
	t.Helper()
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(strings.Repeat(filepath.Base(p), n)), 0o644); err != nil {
		t.Fatal(err)
	}
}

// Done-when of iteration 3: an existing library is imported and what is missing is visible.
func TestExistingLibraryImport(t *testing.T) {
	cfg := testConfig(t)
	movies := filepath.Join(cfg.DataDir, "media", "movies")
	writeFile(t, filepath.Join(movies, "Heat (1995)", "Heat (1995) [Bluray-1080p].mkv"), 100)
	writeFile(t, filepath.Join(movies, "Alien (1979) {tmdb-348}", "Alien.1979.720p.WEB-DL.mkv"), 100)
	writeFile(t, filepath.Join(movies, "misc", "home video.mkv"), 10)
	writeFile(t, filepath.Join(cfg.DataDir, "downloads", "manual", "Ronin.1998.1080p.BluRay.x264-GRP.mkv"), 50)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a, err := New(ctx, cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), "test")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	a.Start(ctx)
	// Nothing is scanned by itself at start (heavy on a NAS): the scan is asked for.
	time.Sleep(200 * time.Millisecond)
	if n := a.Repo.CountEntities(ctx, core.KindMovie); n != 0 {
		t.Fatalf("the library was scanned at start: %d movies", n)
	}
	go a.Scanner.ScanAll(ctx)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && a.Repo.CountEntities(ctx, core.KindMovie) < 2 {
		time.Sleep(20 * time.Millisecond)
	}
	// A movie that is wanted but not on disk.
	if _, err := a.Engine.Add(ctx, core.Entity{Kind: core.KindMovie, Title: "Ronin", Year: 1998, Monitored: true}, false); err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(a.Web)
	defer srv.Close()
	jar, _ := cookiejar.New(nil)
	w := &webClient{t: t, base: srv.URL, c: &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	w.setup()
	get := func(path string) string {
		resp, err := w.c.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return string(b)
	}
	have := get("/movies?filter=have")
	if !strings.Contains(have, "Heat (1995)") || !strings.Contains(have, "Alien (1979)") || strings.Contains(have, "Ronin") {
		t.Fatalf("downloaded list: %s", have)
	}
	if missing := get("/movies?filter=missing"); !strings.Contains(missing, "Ronin (1998)") || strings.Contains(missing, "Heat") {
		t.Fatalf("missing list: %s", missing)
	}
	if up := get("/movies?filter=upgradable"); !strings.Contains(up, "Alien (1979)") || strings.Contains(up, "Heat") {
		t.Fatalf("upgradable list (WEBDL-720p is below the HD cutoff): %s", up)
	}
	if wanted := get("/wanted"); !strings.Contains(wanted, "Ronin (1998)") {
		t.Fatalf("wanted: %s", wanted)
	}
	if un := get("/library/files?status=unmapped"); !strings.Contains(un, "home video.mkv") {
		t.Fatalf("unmapped: %s", un)
	}
	// Manual import of the loose Ronin file: the page guesses the item, the import places it.
	page := get("/library/import?path=" + url.QueryEscape(filepath.Join(cfg.DataDir, "downloads", "manual")))
	if !strings.Contains(page, "Ronin.1998.1080p.BluRay.x264-GRP.mkv") || !strings.Contains(page, "selected") {
		t.Fatalf("manual import page: %s", page)
	}
	ronin, _ := a.Repo.Entities(ctx, entityFilterTitle("Ronin"))
	code, _, body := w.post("/library/import", url.Values{"file": {filepath.Join(cfg.DataDir, "downloads", "manual", "Ronin.1998.1080p.BluRay.x264-GRP.mkv")},
		"entity_id": {itoa(ronin[0].ID)}, "quality": {"Bluray-1080p"}})
	if code != http.StatusSeeOther || !a.Repo.HasFile(ctx, ronin[0].ID) {
		t.Fatalf("manual import: %d %s", code, body)
	}
	if _, err := os.Stat(filepath.Join(movies, "Ronin (1998)", "Ronin (1998) [Bluray-1080p].mkv")); err != nil {
		t.Fatal(err)
	}
}
