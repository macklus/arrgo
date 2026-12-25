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
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/macklus/arrgo/internal/core"
)

// The setup's folders step scans the library only when "Scan the library now" is ticked.
func TestSetupScansOnlyWhenAsked(t *testing.T) {
	for _, scan := range []bool{false, true} {
		cfg := testConfig(t)
		movies := filepath.Join(cfg.DataDir, "media", "movies")
		writeFile(t, filepath.Join(movies, "Heat (1995)", "Heat (1995) [Bluray-1080p].mkv"), 100)
		ctx, cancel := context.WithCancel(context.Background())
		a, err := New(ctx, cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), "test")
		if err != nil {
			t.Fatal(err)
		}
		a.Start(ctx)
		srv := httptest.NewServer(a.Web)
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
		form := url.Values{"_csrf": {tok}, "path_movie": {movies}, "monitor": {"on"}}
		if scan {
			form.Set("scan_now", "on")
		}
		resp, err := w.c.PostForm(srv.URL+"/setup/library", form)
		if err != nil || resp.Header.Get("Location") != "/" {
			t.Fatalf("finish: %v %v", resp, err)
		}
		resp.Body.Close()
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) && a.Repo.CountEntities(ctx, core.KindMovie) == 0 {
			time.Sleep(20 * time.Millisecond)
		}
		if got := a.Repo.CountEntities(ctx, core.KindMovie) > 0; got != scan {
			t.Errorf("scan ticked %v: library scanned %v", scan, got)
		}
		if !scan {
			// Not scanned at the setup: Settings → Root folders → Scan does it.
			page := w.page("/settings/roots")
			if !strings.Contains(page, `name="back" value="/settings/roots"`) || !strings.Contains(page, ">Scan</button>") {
				t.Fatalf("roots page has no Scan: %s", page)
			}
			roots, _ := a.Repo.RootFolders(ctx, core.KindMovie)
			code, loc, _ := w.post("/library/scan", url.Values{"root_id": {fmt.Sprint(roots[0].ID)}, "back": {"/settings/roots"}})
			if code != http.StatusSeeOther || loc != "/settings/roots" {
				t.Fatalf("scan: %d %q", code, loc)
			}
			deadline := time.Now().Add(3 * time.Second)
			for time.Now().Before(deadline) && a.Repo.CountEntities(ctx, core.KindMovie) == 0 {
				time.Sleep(20 * time.Millisecond)
			}
			if a.Repo.CountEntities(ctx, core.KindMovie) == 0 {
				t.Error("the Scan button did not scan the folder")
			}
		}
		srv.Close()
		cancel()
		a.Close()
	}
}
