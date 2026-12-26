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

	"github.com/macklus/arrgo/internal/store"
)

// Settings → Download sources: a tile with a logo per kind, a page per kind with its sources
// and what it still needs, and actions that come back to the page they were made from.
func TestDownloadSourcesPages(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a, err := New(ctx, testConfig(t), slog.New(slog.NewTextHandler(io.Discard, nil)), "test")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	a.Start(ctx)
	srv := httptest.NewServer(a.Web)
	defer srv.Close()
	jar, _ := cookiejar.New(nil)
	w := &webClient{t: t, base: srv.URL, c: &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	w.setup()

	_, _, p := w.get("/settings/sources")
	for _, want := range []string{`href="/settings/sources/torznab"`, `src="/static/sources/telegram.svg"`, ">YouTube<", ">RSS feed<",
		"> Download sources</a>", "> Metadata providers</a>", "Not set up"} {
		if !strings.Contains(p, want) {
			t.Fatalf("overview lacks %s: %s", want, p)
		}
	}
	if strings.Contains(p, `href="/settings/telegram"`) {
		t.Fatal("the Telegram section is still in the settings menu")
	}
	// A usenet indexer page says it needs a usenet client.
	if _, _, p = w.get("/settings/sources/newznab"); !strings.Contains(p, "SABnzbd or NZBGet") || !strings.Contains(p, `href="/settings/sources/new?type=newznab"`) {
		t.Fatalf("newznab page: %s", p)
	}
	// Torrent sources ask for the tracker's minimum seeding; usenet ones do not.
	if _, _, p = w.get("/settings/sources/new?type=torznab"); !strings.Contains(p, `name="cfg_seed_days"`) || !strings.Contains(p, "Minimum seeding (days)") {
		t.Fatalf("torznab form: %s", p)
	}
	if _, _, p = w.get("/settings/sources/new?type=newznab"); strings.Contains(p, `name="cfg_seed_days"`) {
		t.Fatal("a usenet indexer asks for a minimum seeding")
	}
	// Adding a feed comes back to the feeds page, which lists it.
	if _, loc, _ := w.post("/settings/sources", url.Values{"type": {"rss"}, "name": {"showrss"}, "enabled": {"on"}, "interval": {"120"},
		"cfg_url": {"http://127.0.0.1:1/feed.xml"}, "cfg_seed_days": {"7"}}); loc != "/settings/sources/rss" {
		t.Fatalf("save goes to %q", loc)
	}
	if comps, _ := a.Repo.Components(ctx, store.TableSources); len(comps) == 0 || comps[len(comps)-1].Get("seed_days") != "7" {
		t.Fatalf("feed saved without its minimum seeding: %+v", comps)
	}
	if _, _, p = w.get("/settings/sources/rss"); !strings.Contains(p, "showrss") || !strings.Contains(p, "127.0.0.1:1/feed.xml") {
		t.Fatalf("rss page: %s", p)
	}
	if _, _, p = w.get("/settings/sources"); !strings.Contains(p, "All sources") || !strings.Contains(p, "1 feed") {
		t.Fatalf("overview after adding: %s", p)
	}
	// Read now from the overview comes back to the overview; a foreign back is ignored.
	if _, loc, _ := w.post("/settings/sources/1/poll", url.Values{"back": {"/settings/sources"}}); loc != "/settings/sources" {
		t.Fatalf("poll goes to %q", loc)
	}
	if _, loc, _ := w.post("/settings/sources/1/poll", url.Values{"back": {"https://evil.example/"}}); loc != "/settings/sources" {
		t.Fatalf("poll with a foreign back goes to %q", loc)
	}
	if _, loc, _ := w.post("/settings/sources/1/delete", url.Values{}); loc != "/settings/sources/rss" {
		t.Fatalf("delete goes to %q", loc)
	}
}

// Every indexer of a Jackett is added at once, as Torznab indexers or as RSS feeds; running it
// again adds only what is new.
func TestJackettImport(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	indexers := `<indexers><indexer id="1337x" configured="true"><title>1337x</title></indexer>` +
		`<indexer id="dontorrent" configured="true"><title>DonTorrent</title></indexer></indexers>`
	jackett := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("apikey") != "jk" {
			io.WriteString(w, `<error code="100" description="Invalid API Key"/>`)
			return
		}
		if r.URL.Query().Get("t") == "indexers" {
			io.WriteString(w, indexers)
			return
		}
		io.WriteString(w, `<?xml version="1.0"?><rss version="2.0"><channel></channel></rss>`)
	}))
	defer jackett.Close()
	a, err := New(ctx, testConfig(t), slog.New(slog.NewTextHandler(io.Discard, nil)), "test")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	a.Start(ctx)
	srv := httptest.NewServer(a.Web)
	defer srv.Close()
	jar, _ := cookiejar.New(nil)
	w := &webClient{t: t, base: srv.URL, c: &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	w.setup()

	if _, _, p := w.get("/settings/sources/torznab"); !strings.Contains(p, "Add every indexer of Jackett") || !strings.Contains(p, `name="mode" value="torznab" checked`) {
		t.Fatalf("import form: %s", p)
	}
	// A wrong key says so and adds nothing.
	w.post("/settings/sources/jackett", url.Values{"url": {jackett.URL}, "api_key": {"bad"}, "mode": {"torznab"}})
	if _, _, p := w.get("/settings/sources/torznab"); !strings.Contains(p, "Invalid API Key") {
		t.Fatalf("bad key: %s", p)
	}
	// Jackett's "all" address cannot be added: it reads every indexer as one source.
	allURL := jackett.URL + "/api/v2.0/indexers/all/results/torznab/"
	if code, _, p := w.post("/settings/sources", url.Values{"type": {"torznab"}, "name": {"all"}, "enabled": {"on"}, "interval": {"120"},
		"cfg_url": {allURL}, "cfg_api_key": {"jk"}}); code != http.StatusUnprocessableEntity || !strings.Contains(p, "Add every indexer of Jackett") {
		t.Fatalf("all address saved: %d %s", code, p)
	}
	// One added before is disabled by the import.
	allID, _ := a.Repo.SaveComponent(ctx, store.TableSources, store.Component{Name: "Jackett all", Type: "torznab", Enabled: true, Interval: 7200,
		Config: map[string]string{"url": allURL, "api_key": "jk"}})
	// A source named like an indexer already exists: the new one gets another name.
	a.Repo.SaveComponent(ctx, store.TableSources, store.Component{Name: "1337x", Type: "rss", Enabled: false, Interval: 7200,
		Config: map[string]string{"url": "http://elsewhere/feed"}})
	if _, loc, _ := w.post("/settings/sources/jackett", url.Values{"url": {jackett.URL + "/UI/Dashboard"}, "api_key": {"jk"}, "mode": {"torznab"},
		"categories": {"2000, 5000"}}); loc != "/settings/sources/torznab" {
		t.Fatalf("import goes to %q", loc)
	}
	_, _, p := w.get("/settings/sources/torznab")
	if !strings.Contains(p, "Added 2 of the 2 indexers of Jackett as Torznab indexers.") || !strings.Contains(p, "DonTorrent") || !strings.Contains(p, "1337x (Jackett)") ||
		!strings.Contains(p, "“all” address was disabled") {
		t.Fatalf("after import: %s", p)
	}
	if all, _ := a.Repo.Component(ctx, store.TableSources, allID); all.Enabled {
		t.Fatal("the all source is still enabled")
	}
	// It cannot be enabled again.
	w.post(fmt.Sprintf("/settings/sources/%d/toggle", allID), url.Values{})
	if all, _ := a.Repo.Component(ctx, store.TableSources, allID); all.Enabled {
		t.Fatal("the all source was enabled again")
	}
	comps, _ := a.Repo.Components(ctx, store.TableSources)
	var torznabs, feeds []store.Component
	for _, c := range comps {
		switch {
		case c.Type == "torznab" && c.ID != allID:
			torznabs = append(torznabs, c)
		case c.Type == "rss" && strings.HasPrefix(c.Get("url"), jackett.URL):
			feeds = append(feeds, c)
		}
	}
	if len(torznabs) != 2 || torznabs[0].Get("url") != jackett.URL+"/api/v2.0/indexers/1337x/results/torznab/" ||
		torznabs[0].Get("api_key") != "jk" || torznabs[0].Get("categories") != "2000,5000" {
		t.Fatalf("torznab sources %+v", torznabs)
	}
	// Each indexer is disabled and enabled again from the table, keeping its settings.
	if !strings.Contains(p, fmt.Sprintf(`action="/settings/sources/%d/toggle"`, torznabs[0].ID)) {
		t.Fatalf("no Disable button: %s", p)
	}
	w.post(fmt.Sprintf("/settings/sources/%d/toggle", torznabs[0].ID), url.Values{"back": {"/settings/sources/torznab"}})
	if c, _ := a.Repo.Component(ctx, store.TableSources, torznabs[0].ID); c.Enabled || c.Get("api_key") != "jk" {
		t.Fatalf("after disable %+v", c)
	}
	if _, _, p := w.get("/settings/sources/torznab"); !strings.Contains(p, "disabled: it is no longer read nor searched") {
		t.Fatalf("disable message: %s", p)
	}
	w.post(fmt.Sprintf("/settings/sources/%d/toggle", torznabs[0].ID), url.Values{})
	if c, _ := a.Repo.Component(ctx, store.TableSources, torznabs[0].ID); !c.Enabled {
		t.Fatal("not enabled again")
	}
	// Again, with the stored key: nothing new.
	w.post("/settings/sources/jackett", url.Values{"url": {jackett.URL}, "mode": {"torznab"}})
	if _, _, p := w.get("/settings/sources/torznab"); !strings.Contains(p, "Added 0 of the 2") || !strings.Contains(p, "2 were already added") {
		t.Fatalf("second import: %s", p)
	}
	// As RSS feeds: one feed per indexer, with the key in its address like Jackett's own links.
	w.post("/settings/sources/jackett", url.Values{"url": {jackett.URL}, "mode": {"rss"}})
	comps, _ = a.Repo.Components(ctx, store.TableSources)
	for _, c := range comps {
		if c.Type == "rss" && strings.HasPrefix(c.Get("url"), jackett.URL) {
			feeds = append(feeds, c)
		}
	}
	if len(feeds) != 2 || !strings.Contains(feeds[0].Get("url"), "apikey=jk") || !strings.Contains(feeds[0].Get("url"), "t=search") {
		t.Fatalf("rss feeds %+v", feeds)
	}
}

// Every indexer of a Prowlarr is added at once, as it is in Prowlarr (torrent → Torznab,
// usenet → Newznab, disabled stays disabled) or as RSS feeds; running it again adds only what
// is new.
func TestProwlarrImport(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	prowlarr := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/indexer" {
			if r.Header.Get("X-Api-Key") != "pk" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			io.WriteString(w, `[{"id":1,"name":"1337x","enable":true,"protocol":"torrent","privacy":"public"},`+
				`{"id":2,"name":"NZBgeek","enable":true,"protocol":"usenet","privacy":"private"},`+
				`{"id":3,"name":"Old tracker","enable":false,"protocol":"torrent","privacy":"public"}]`)
			return
		}
		io.WriteString(w, `<?xml version="1.0"?><rss version="2.0"><channel></channel></rss>`)
	}))
	defer prowlarr.Close()
	a, err := New(ctx, testConfig(t), slog.New(slog.NewTextHandler(io.Discard, nil)), "test")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	a.Start(ctx)
	srv := httptest.NewServer(a.Web)
	defer srv.Close()
	jar, _ := cookiejar.New(nil)
	w := &webClient{t: t, base: srv.URL, c: &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	w.setup()

	for _, page := range []string{"torznab", "newznab", "rss"} {
		if _, _, p := w.get("/settings/sources/" + page); !strings.Contains(p, "Add every indexer of Prowlarr") {
			t.Fatalf("no Prowlarr import on the %s page: %s", page, p)
		}
	}
	w.post("/settings/sources/prowlarr", url.Values{"url": {prowlarr.URL}, "api_key": {"bad"}, "mode": {"origin"}})
	if _, _, p := w.get("/settings/sources/torznab"); !strings.Contains(p, "Prowlarr refused the API key") {
		t.Fatalf("bad key: %s", p)
	}
	if _, _, p := w.get("/settings/sources/torznab"); !strings.Contains(p, `name="seed_days"`) {
		t.Fatalf("no minimum seeding in the import form: %s", p)
	}
	if _, loc, _ := w.post("/settings/sources/prowlarr", url.Values{"url": {prowlarr.URL + "/indexers"}, "api_key": {"pk"}, "mode": {"origin"},
		"back": {"/settings/sources/newznab"}, "seed_days": {"7"}}); loc != "/settings/sources/newznab" {
		t.Fatalf("import goes to %q", loc)
	}
	_, _, p := w.get("/settings/sources/newznab")
	if !strings.Contains(p, "Added 3 of the 3 indexers of Prowlarr: 2 torrent indexers as Torznab, 1 usenet indexers as Newznab.") ||
		!strings.Contains(p, "1 are disabled, as they are in Prowlarr") || !strings.Contains(p, "NZBgeek") {
		t.Fatalf("after import: %s", p)
	}
	byName := map[string]store.Component{}
	comps, _ := a.Repo.Components(ctx, store.TableSources)
	for _, c := range comps {
		byName[c.Name] = c
	}
	// The minimum seeding of the form goes to the torrent indexers only.
	if c := byName["1337x"]; c.Type != "torznab" || !c.Enabled || c.Get("url") != prowlarr.URL+"/1/api" || c.Get("api_key") != "pk" || c.Get("seed_days") != "7" {
		t.Fatalf("1337x %+v", c)
	}
	if c := byName["NZBgeek"]; c.Type != "newznab" || c.Get("url") != prowlarr.URL+"/2/api" || c.Get("seed_days") != "" {
		t.Fatalf("NZBgeek %+v", c)
	}
	if c := byName["Old tracker"]; c.Type != "torznab" || c.Enabled {
		t.Fatalf("a disabled indexer must be imported disabled: %+v", c)
	}
	// The stored address and key are offered again, and a second run adds nothing.
	if _, _, p := w.get("/settings/sources/torznab"); !strings.Contains(p, `value="`+prowlarr.URL+`"`) || !strings.Contains(p, "stored (leave empty to keep)") {
		t.Fatalf("stored Prowlarr not offered: %s", p)
	}
	w.post("/settings/sources/prowlarr", url.Values{"url": {prowlarr.URL}, "mode": {"origin"}})
	if _, _, p := w.get("/settings/sources/torznab"); !strings.Contains(p, "Added 0 of the 3") || !strings.Contains(p, "3 were already added") {
		t.Fatalf("second import: %s", p)
	}
	// As RSS feeds: names already taken get "(RSS)", usenet feeds are marked as NZB.
	w.post("/settings/sources/prowlarr", url.Values{"url": {prowlarr.URL}, "mode": {"rss"}})
	comps, _ = a.Repo.Components(ctx, store.TableSources)
	feeds := map[string]store.Component{}
	for _, c := range comps {
		if c.Type == "rss" {
			feeds[c.Name] = c
		}
	}
	if len(feeds) != 3 || !strings.Contains(feeds["1337x (RSS)"].Get("url"), "apikey=pk") || feeds["NZBgeek (RSS)"].Get("usenet") != "true" ||
		feeds["1337x (RSS)"].Get("usenet") != "false" {
		t.Fatalf("rss feeds %+v", feeds)
	}
}
