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
)

// The search flow: a title is resolved in the content databases, then checked in arrgo's
// own databases: available in a source (download it), in no source (want it), or in the
// library (open it).
func TestSearchStates(t *testing.T) {
	cfg := testConfig(t)
	fakes := newFakes(t, cfg.DataDir)
	tmdb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/search/movie":
			io.WriteString(w, `{"results":[{"id":329865,"title":"Arrival","release_date":"2016-11-10"},{"id":686,"title":"Contact","release_date":"1997-07-11"}]}`)
		case "/movie/686":
			io.WriteString(w, `{"id":686,"title":"Contact","release_date":"1997-07-11","imdb_id":"tt0118884","status":"Released"}`)
		default:
			w.WriteHeader(404)
		}
	}))
	defer tmdb.Close()
	cfg.TMDB.URL, cfg.TMDB.APIKey = tmdb.URL, "k"
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a, err := New(ctx, cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), "test")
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
	w.post("/settings/sources", url.Values{"type": {"torznab"}, "name": {"jackett"}, "enabled": {"on"}, "interval": {"120"},
		"cfg_url": {fakes.torznab.URL}, "cfg_categories": {"2000"}})
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) && len(a.Index.CountBySource(ctx)) == 0 {
		time.Sleep(20 * time.Millisecond)
	}

	page := w.page("/search?q=" + url.QueryEscape("a") + "&kind=movie")
	arrival, contact := section(page, "Arrival"), section(page, "Contact")
	if !strings.Contains(arrival, "Available · 2 releases · best WEBDL-1080p") || !strings.Contains(arrival, "Download") {
		t.Fatalf("Arrival should be available to download: %s", arrival)
	}
	if !strings.Contains(contact, "Not in any source yet") || !strings.Contains(contact, "Want it") {
		t.Fatalf("Contact should be wanted: %s", contact)
	}

	// Want it: added to the library, monitored, waiting for a release.
	code, loc, body := w.post("/search/add", url.Values{"kind": {"movie"}, "key": {"tmdb:686"}, "q": {"a"}})
	if code != http.StatusSeeOther || !strings.HasPrefix(loc, "/movies/") {
		t.Fatalf("add: %d %q %s", code, loc, body)
	}
	page = w.page("/search?q=a&kind=movie")
	contact = section(page, "Contact")
	// Searching right after the add, then wanted: either way it opens its page.
	if !strings.Contains(contact, `href="`+loc+`"`) || !strings.Contains(contact, ">Open<") || strings.Contains(contact, "Want it") {
		t.Fatalf("Contact should now open its page: %s", contact)
	}
}

// section returns the result card of a title on the search page.
func section(page, title string) string {
	i := strings.Index(page, "<strong>"+title+"</strong>")
	if i < 0 {
		return ""
	}
	start := strings.LastIndex(page[:i], `<div class="card-row">`)
	end := strings.Index(page[i:], `<div class="card-row">`)
	if end < 0 {
		end = len(page) - i
	}
	return page[start : i+end]
}
