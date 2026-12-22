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
		">Download sources<", ">Metadata providers<", "Not set up"} {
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
	// Adding a feed comes back to the feeds page, which lists it.
	if _, loc, _ := w.post("/settings/sources", url.Values{"type": {"rss"}, "name": {"showrss"}, "enabled": {"on"}, "interval": {"120"},
		"cfg_url": {"http://127.0.0.1:1/feed.xml"}}); loc != "/settings/sources/rss" {
		t.Fatalf("save goes to %q", loc)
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
