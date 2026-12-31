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
	"time"

	"github.com/macklus/arrgo/internal/catalog"
	"github.com/macklus/arrgo/internal/core"
)

// fakeTVmaze serves a two-show index, a search that only the live API answers ("Live
// only"), one show with episodes and a failing show.
func fakeTVmaze(t *testing.T) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/shows" && r.URL.Query().Get("page") == "0":
			io.WriteString(w, `[{"id":1,"name":"Severance","premiered":"2022-02-18","weight":98,"externals":{"imdb":"tt11280740"}},
				{"id":2,"name":"Lost","premiered":"2004-09-22","weight":90}]`)
		case r.URL.Path == "/shows":
			http.NotFound(w, r)
		case r.URL.Path == "/search/shows":
			io.WriteString(w, `[{"show":{"id":3,"name":"Live only","premiered":"2020-01-01"}}]`)
		case r.URL.Path == "/shows/1":
			io.WriteString(w, `{"id":1,"name":"Severance","premiered":"2022-02-18","_embedded":{"episodes":[
				{"name":"Good News About Hell","season":1,"number":1,"airdate":"2022-02-18"}]}}`)
		default:
			http.Error(w, "boom", http.StatusInternalServerError)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

// Live providers start disconnected here (catalog.live_providers is off in tests). Once
// connected, TVmaze copies its show index locally and answers searches from it, while
// details and episodes still come live; a failing call turns its tile red; the local copy
// can be turned off; disconnecting stops it being asked.
func TestLiveProviders(t *testing.T) {
	liveBaseURL["tvmaze"] = fakeTVmaze(t).URL
	defer delete(liveBaseURL, "tvmaze")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a, err := New(ctx, testConfig(t), slog.New(slog.NewTextHandler(io.Discard, nil)), "test")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	a.ctx = ctx
	srv := httptest.NewServer(a.Web)
	defer srv.Close()
	jar, _ := cookiejar.New(nil)
	w := &webClient{t: t, base: srv.URL, c: &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	w.setup()

	p := w.page("/settings/providers")
	if !strings.Contains(p, "Live providers") || strings.Count(p, `class="ptile off"`) != tileCatalogs()+len(liveDefs) {
		t.Fatalf("every tile grey before connecting: %s", p)
	}
	for _, d := range liveDefs {
		if resp, err := http.Get(srv.URL + "/static/providers/" + d.Info.Name + ".svg"); err != nil || resp.StatusCode != http.StatusOK {
			t.Fatalf("logo of %s: %v", d.Info.Name, resp)
		}
	}
	if _, err := a.Meta.Lookup(ctx, core.Query{Kind: core.KindTV, Text: "tvmaze: Lost"}); err != catalog.ErrNotConfigured {
		t.Fatalf("a disconnected provider was asked: %v", err)
	}

	w.post("/settings/providers/tvmaze/connect", url.Values{})
	db := a.MetaDBs["tvmaze"]
	// Connecting does not copy anything: the local copy is indexed only when turned on.
	time.Sleep(100 * time.Millisecond)
	if db.State(ctx, "last_sync") != "" || a.CatalogEnabled("tvmaze") {
		t.Fatal("the local copy started by itself")
	}
	w.post("/settings/providers/tvmaze/local", url.Values{"enabled": {"on"}})
	for i := 0; db.State(ctx, "last_sync") == ""; i++ {
		if i > 100 {
			t.Fatal("the local copy was not indexed")
		}
		time.Sleep(50 * time.Millisecond)
	}
	// The titles are counted after the run, in the background: the page shows the new count
	// once that ends.
	for i := 0; ; i++ {
		c, ok := a.CatalogInfo(ctx).LocalCopy("tvmaze")
		if ok && c.Items == 2 {
			break
		}
		if i > 100 {
			t.Fatalf("local copy: %+v", c)
		}
		time.Sleep(50 * time.Millisecond)
	}
	res, err := a.Meta.Lookup(ctx, core.Query{Kind: core.KindTV, Text: "tvmaze: Lost"})
	if err != nil || len(res) != 1 || res[0].Title != "Lost" || catalog.Key(res[0]) != "tvmaze:2" {
		t.Fatalf("search from the local copy: %v %+v", err, res)
	}
	e, err := a.Meta.Get(ctx, core.KindTV, "tvmaze:1")
	if err != nil || len(e.Children) != 1 {
		t.Fatalf("details and episodes live: %v %+v", err, e)
	}
	if p := w.page("/settings/providers?p=tvmaze"); !strings.Contains(p, "Local copy") || !strings.Contains(p, "2 titles local") ||
		!strings.Contains(p, `class="ptile on"`) {
		t.Fatalf("tvmaze panel: %s", p)
	}

	if _, err := a.Meta.Get(ctx, core.KindTV, "tvmaze:99"); err == nil {
		t.Fatal("a failing call succeeded")
	}
	if p := w.page("/settings/providers?p=tvmaze"); !strings.Contains(p, `class="ptile err"`) || !strings.Contains(p, "Last call failed") {
		t.Fatalf("failed call not shown in red: %s", p)
	}

	w.post("/settings/providers/tvmaze/local", url.Values{})
	if a.CatalogEnabled("tvmaze") {
		t.Fatal("the local copy is still on")
	}
	if res, _ := a.Meta.Lookup(ctx, core.Query{Kind: core.KindTV, Text: "tvmaze: Lost"}); len(res) != 1 || res[0].Title != "Live only" {
		t.Fatalf("without the copy, searches go live: %+v", res)
	}

	w.post("/settings/providers/tvmaze/disconnect", url.Values{})
	if p := w.page("/settings/providers"); strings.Count(p, `class="ptile off"`) != tileCatalogs()+len(liveDefs) {
		t.Fatalf("tvmaze still connected: %s", p)
	}
}

// With catalog.live_providers on (the default), keyless providers are connected from the
// first start; an admin's disconnect wins.
func TestLiveProvidersAutoconnect(t *testing.T) {
	ctx := context.Background()
	cfg := testConfig(t)
	cfg.Catalog.LiveProviders = true
	a, err := New(ctx, cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), "test")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	d, _ := liveDefOf("wikidata")
	if !a.liveOn(d)() {
		t.Fatal("wikidata is not connected by default")
	}
	if err := a.SaveLive(ctx, "wikidata", false, nil); err != nil || a.liveOn(d)() {
		t.Fatalf("disconnect did not win: %v", err)
	}
}

// tileCatalogs is how many catalogs have a tile of their own (local copies are shown in
// their provider's panel).
func tileCatalogs() int {
	n := 0
	for _, d := range catalogDefs {
		if !d.Live {
			n++
		}
	}
	return n
}
