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

	"github.com/macklus/arrgo/internal/catalog/metadb"
	"github.com/macklus/arrgo/internal/core"
)

// Releases from a source are identified: in the local TMDB catalog (Fight Club under its
// Spanish title) and live (Arrival, from the TMDB API); the Available page shows it, and the
// library item finds the release under the other title.
func TestIndexedReleasesIdentified(t *testing.T) {
	cfg := testConfig(t)
	fakes := newFakes(t, cfg.DataDir)
	fakes.feed = `<rss><channel>
<item><title>Arrival.2016.1080p.WEB-DL.x264-GRP</title><guid>arrival-1080</guid><torznab:attr name="magneturl" value="magnet:?xt=urn:btih:aaaa"/></item>
<item><title>Arrival.2016.CAM-BAD</title><guid>arrival-cam</guid><torznab:attr name="magneturl" value="magnet:?xt=urn:btih:bbbb"/></item>
<item><title>El.Club.De.La.Lucha.1999.1080p.BluRay.x264-GRP</title><guid>club</guid><torznab:attr name="magneturl" value="magnet:?xt=urn:btih:cccc"/></item>
<item><title>Nobody.Knows.This.2011.1080p.BluRay.x264-GRP</title><guid>nobody</guid><torznab:attr name="magneturl" value="magnet:?xt=urn:btih:dddd"/></item>
</channel></rss>`
	cfg.TMDB.URL, cfg.TMDB.APIKey = fakes.tmdb.URL, "k"
	cfg.Index.Identify.LivePerMinute = 20
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a, err := New(ctx, cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), "test")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	err = a.MetaTMDB.Put(ctx, []metadb.Record{{Kind: core.KindMovie, ID: "550", Popularity: 50, Entity: &core.Entity{Kind: core.KindMovie,
		Title: "Fight Club", Year: 1999, IDs: map[string]string{"tmdb": "550", "imdb": "tt0137523"},
		Extra: map[string]string{"alt_titles": "El club de la lucha"}}}})
	if err != nil {
		t.Fatal(err)
	}
	fc, err := a.Engine.Add(ctx, core.Entity{Kind: core.KindMovie, Title: "Fight Club", Year: 1999, Monitored: true,
		IDs: map[string]string{"tmdb": "550"}}, false)
	if err != nil {
		t.Fatal(err)
	}
	a.Start(ctx)
	srv := httptest.NewServer(a.Web)
	defer srv.Close()
	jar, _ := cookiejar.New(nil)
	w := &webClient{t: t, base: srv.URL, c: &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	w.setup()
	w.post("/settings/sources", url.Values{"type": {"torznab"}, "name": {"jackett"}, "enabled": {"on"}, "interval": {"3600"},
		"cfg_url": {fakes.torznab.URL}, "cfg_api_key": {"x"}, "cfg_categories": {"2000"}})

	deadline := time.Now().Add(10 * time.Second)
	for {
		st, _ := a.Index.IdentStats(ctx)
		if st.Items == 4 && st.Identified == 3 && st.Pending == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("identification did not finish: %+v", st)
		}
		time.Sleep(50 * time.Millisecond)
	}
	get := func(path string) string {
		resp, err := w.c.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return string(b)
	}
	p := get("/available")
	// Identified releases can be downloaded; the one nobody knows can only be searched.
	for _, want := range []string{"3 identified (75%) as 2 titles", `href="/search?kind=movie&amp;q=Nobody`} {
		if !strings.Contains(p, want) {
			t.Errorf("available page lacks %q", want)
		}
	}
	if n := strings.Count(p, `aria-label="Download this release"`); n != 3 {
		t.Errorf("%d download buttons", n)
	}
	if p := get("/available?identified=no"); !strings.Contains(p, "Nobody.Knows.This") || strings.Contains(p, "El.Club.De.La.Lucha") {
		t.Errorf("not identified filter: %s", p)
	}
	if p := get("/available?identified=yes"); strings.Contains(p, "Nobody.Knows.This") || !strings.Contains(p, "El.Club.De.La.Lucha") {
		t.Errorf("identified filter: %s", p)
	}
	// The library item finds its release under the Spanish title: the identification
	// searched it at once (without a download client the grab fails and blocklists it).
	res, err := a.Engine.Candidates(ctx, fc, false)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, r := range res.Ranked {
		found = found || r.Title == "El.Club.De.La.Lucha.1999.1080p.BluRay.x264-GRP"
	}
	for _, r := range res.Rejections {
		found = found || r.Release.Title == "El.Club.De.La.Lucha.1999.1080p.BluRay.x264-GRP"
	}
	if !found {
		t.Fatalf("candidates of Fight Club: %+v", res)
	}
}
