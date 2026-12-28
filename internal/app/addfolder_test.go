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
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/store"
)

// Adding by hand, the item's folder can be chosen in its root folder (browsed there, never
// outside it): it is added with that folder and the folder is scanned, so what is already
// there is imported.
func TestAddWithExistingFolder(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a, err := New(ctx, testConfig(t), slog.New(slog.NewTextHandler(io.Discard, nil)), "test")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	a.ctx = ctx
	a.Start(ctx)
	srv := httptest.NewServer(a.Web)
	defer srv.Close()
	jar, _ := cookiejar.New(nil)
	w := &webClient{t: t, base: srv.URL, c: &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	w.setup()

	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "Heat (1995)"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "Heat (1995)", "Heat.1995.1080p.BluRay.x264-GRP.mkv"), make([]byte, 1024), 0o644); err != nil {
		t.Fatal(err)
	}
	var profile int64
	ps, _ := a.Repo.Profiles(ctx)
	for _, p := range ps {
		if p.Kind == string(core.KindMovie) {
			profile = p.ID
		}
	}
	root, err := a.Repo.SaveRootFolder(ctx, store.RootFolder{Kind: core.KindMovie, Path: dir, ProfileID: profile})
	if err != nil {
		t.Fatal(err)
	}
	rid := fmt.Sprint(root)

	if _, _, p := w.get("/movies/add"); !strings.Contains(p, `id="dest-hand"`) || !strings.Contains(p, "/library/browse-dest?") ||
		!strings.Contains(p, `id="title-hand"`) {
		t.Fatalf("add form without the destination: %s", p)
	}
	_, _, p := w.get("/library/browse-dest?kind=movie&fid=hand&root_id=" + rid)
	if !strings.Contains(p, "Heat (1995)") || !strings.Contains(p, "/library/dest-use?") {
		t.Fatalf("browse: %s", p)
	}
	if code, _, _ := w.get("/library/dest-use?kind=movie&fid=hand&path=..%2F..&root_id=" + rid); code != http.StatusBadRequest {
		t.Fatalf("a folder outside the root folder: %d", code)
	}
	// Chosen: what it holds is shown, the hand form's empty fields are filled, the
	// destination is set.
	_, _, p = w.get("/library/dest-use?kind=movie&fid=hand&title=&year=&path=" + url.QueryEscape("Heat (1995)") + "&root_id=" + rid)
	for _, want := range []string{"1 file here", "Heat.1995.1080p.BluRay.x264-GRP.mkv", "Read as <strong>Heat</strong>", "Bluray-1080p",
		`id="title-hand" required value="Heat" hx-swap-oob`, `id="year-hand"`, `id="path-hand" value="Heat (1995)" hx-swap-oob`} {
		if !strings.Contains(p, want) {
			t.Fatalf("chosen folder lacks %q: %s", want, p)
		}
	}
	if _, loc, _ := w.post("/movies/add", url.Values{"title": {"Heat"}, "year": {"1995"}, "root_id": {rid}, "path": {"../elsewhere"}, "monitored": {"on"}}); !strings.HasPrefix(loc, "/movies/add") {
		t.Fatalf("a folder outside the root accepted: %q", loc)
	}
	_, loc, _ := w.post("/movies/add", url.Values{"title": {"Heat"}, "year": {"1995"}, "root_id": {rid}, "path": {"Heat (1995)"}, "monitored": {"on"}})
	if !strings.HasPrefix(loc, "/movies/") || strings.HasPrefix(loc, "/movies/add") {
		_, _, p := w.get(loc)
		t.Fatalf("add: %q %s", loc, p[strings.Index(p, "<main"):])
	}
	var id int64
	fmt.Sscanf(strings.TrimPrefix(loc, "/movies/"), "%d", &id)
	e, err := a.Repo.Entity(ctx, id)
	if err != nil || e.Path != "Heat (1995)" {
		t.Fatalf("entity %+v %v", e, err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for !a.Repo.HasFile(ctx, id) {
		if time.Now().After(deadline) {
			t.Fatal("the folder's file was not imported")
		}
		time.Sleep(20 * time.Millisecond)
	}
}
