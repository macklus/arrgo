package app

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/store"
)

// A local copy already indexing when the debug mode is turned on (the live providers' copies
// start with arrgo, before the setup) stops after its first titles, and a catalog started in
// debug mode keeps 20.
func TestDebugModeStopsCatalogs(t *testing.T) {
	var pages atomic.Int64
	pages.Store(300)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		if r.URL.Path != "/shows" || int64(page) >= pages.Load() {
			http.NotFound(w, r)
			return
		}
		time.Sleep(20 * time.Millisecond)
		var shows []string
		for i := 0; i < 10; i++ {
			id := page*10 + i + 1
			shows = append(shows, fmt.Sprintf(`{"id":%d,"name":"Show %d","premiered":"2020-01-01","weight":%d}`, id, id, i))
		}
		io.WriteString(w, "["+strings.Join(shows, ",")+"]")
	}))
	defer srv.Close()
	liveBaseURL["tvmaze"] = srv.URL
	defer delete(liveBaseURL, "tvmaze")

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cfg := testConfig(t)
	cfg.Catalog.LiveProviders = true
	a, err := New(ctx, cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), "test")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	a.Start(ctx)
	db := a.MetaDBs["tvmaze"]
	// Local copies never start by themselves: the admin turns this one on.
	if err := a.SaveCatalog(ctx, "tvmaze", true, nil); err != nil {
		t.Fatal(err)
	}
	if err := a.StartCatalog("tvmaze"); err != nil {
		t.Fatal(err)
	}
	waitUntil := func(what string, ok func() bool) {
		t.Helper()
		deadline := time.Now().Add(20 * time.Second)
		for time.Now().Before(deadline) {
			if ok() {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s", what)
	}
	waitUntil("the copy to start", func() bool { return a.catalogRunning("tvmaze") })
	// While it runs, its progress is known: titles read (TVmaze does not tell its size).
	waitUntil("progress", func() bool {
		c, ok := a.CatalogInfo(ctx).LocalCopy("tvmaze")
		return ok && c.Running && c.Read > 0 && c.Fraction == -1
	})
	a.Repo.SetSetting(ctx, store.SettingDebugLimit, "true")
	waitUntil("the copy to stop", func() bool { return !a.catalogRunning("tvmaze") })
	if n := db.Count(ctx)[core.KindTV]; n == 0 || n >= 3000 {
		t.Fatalf("%d titles after the debug mode was turned on", n)
	}
	if db.State(ctx, "last_sync") == "" {
		t.Fatal("a sync stopped by the debug mode counts as indexed")
	}

	// Started in debug mode: 20 titles.
	if err := a.StartCatalog("tvmaze"); err != nil {
		t.Fatal(err)
	}
	waitUntil("the second sync", func() bool { return !a.catalogRunning("tvmaze") })
	if n := db.Count(ctx)[core.KindTV]; n != store.DebugItems {
		t.Fatalf("%d titles in debug mode", n)
	}
	if c, _ := a.CatalogInfo(ctx).LocalCopy("tvmaze"); !c.Limited {
		t.Fatal("a catalog cut by the debug mode is not shown as such")
	}

	// Nothing happens while the debug mode is on.
	a.ReindexLimitedCatalogs(ctx)
	if a.catalogRunning("tvmaze") {
		t.Fatal("indexed again while the debug mode is on")
	}
	// Turned off: the whole catalog is indexed again, not only the changes since the cut (a
	// smaller one, so the test is quick).
	pages.Store(4)
	a.Repo.SetSetting(ctx, store.SettingDebugLimit, "")
	a.ReindexLimitedCatalogs(ctx)
	waitUntil("the reindex to start", func() bool { return a.catalogRunning("tvmaze") })
	waitUntil("the reindex", func() bool { return !a.catalogRunning("tvmaze") })
	if n := db.Count(ctx)[core.KindTV]; n != 40 {
		t.Fatalf("%d titles once the debug mode is off, want 40", n)
	}
	if c, _ := a.CatalogInfo(ctx).LocalCopy("tvmaze"); c.Limited || !c.Indexed() {
		t.Fatalf("after the reindex: limited %v, indexed %v", c.Limited, c.Indexed())
	}
}
