package torznab

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/macklus/arrgo/internal/core"
)

const caps = `<caps><searching><search available="yes" supportedParams="q"/>
<tv-search available="yes" supportedParams="q,season,ep,tvdbid"/><movie-search available="yes" supportedParams="q,imdbid,tmdbid"/></searching>
<categories><category id="2000"><subcat id="2040"/></category><category id="5000"/></categories></caps>`

const feed = `<?xml version="1.0"?><rss version="2.0" xmlns:torznab="http://torznab.com/schemas/2015/feed"><channel>
<item><title>Dune.2021.1080p.WEB-DL-GRP</title><guid>g1</guid><link>http://x/dl/1.torrent</link><pubDate>Mon, 02 Jan 2023 10:00:00 +0000</pubDate>
<size>2000</size><enclosure url="http://x/dl/1.torrent" length="2000" type="application/x-bittorrent"/>
<torznab:attr name="seeders" value="42"/><torznab:attr name="category" value="2040"/></item>
<item><title>Other.2020.720p.BluRay-GRP</title><guid>g2</guid><pubDate>Sun, 01 Jan 2023 10:00:00 +0000</pubDate>
<torznab:attr name="magneturl" value="magnet:?xt=urn:btih:abc"/><torznab:attr name="size" value="99"/></item>
</channel></rss>`

func fake(t *testing.T, seen *[]string) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*seen = append(*seen, r.URL.RawQuery)
		if r.URL.Query().Get("apikey") != "key" {
			io.WriteString(w, `<error code="100" description="Incorrect user credentials"/>`)
			return
		}
		if r.URL.Query().Get("t") == "caps" {
			io.WriteString(w, caps)
			return
		}
		io.WriteString(w, feed)
	}))
}

func TestPollAndCursor(t *testing.T) {
	var seen []string
	srv := fake(t, &seen)
	defer srv.Close()
	s := &Source{ID: 7, URL: srv.URL + "/api/v2.0/indexers/all/results/torznab/", APIKey: "key", Categories: []int{2000, 5000}}
	items, cur, err := s.Poll(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 || cur != "1672653600" {
		t.Fatalf("items %d cursor %s", len(items), cur)
	}
	a, b := items[0], items[1]
	if a.Ref != "torrent+http://x/dl/1.torrent" || a.Seeders != 42 || a.Size != 2000 || a.Category != 2040 || a.SourceID != 7 {
		t.Fatalf("item a %+v", a)
	}
	if b.Ref != "magnet:?xt=urn:btih:abc" || b.Size != 99 {
		t.Fatalf("item b %+v", b)
	}
	if !strings.Contains(seen[0], "cat=2000%2C5000") || !strings.Contains(srv.URL+"/api/v2.0/indexers/all/results/torznab/api", "/torznab/api") {
		t.Fatalf("query %s", seen[0])
	}
	items, _, _ = s.Poll(context.Background(), cur)
	if len(items) != 1 {
		t.Fatalf("second poll should only return the newest: %d", len(items))
	}
}

func TestSearchUsesIDs(t *testing.T) {
	var seen []string
	srv := fake(t, &seen)
	defer srv.Close()
	s := &Source{URL: srv.URL + "/api", APIKey: "key"}
	if _, err := s.Search(context.Background(), core.Query{Kind: core.KindMovie, Text: "Dune", Year: 2021,
		IDs: map[string]string{"imdb": "tt1160419", "tmdb": "438631"}}); err != nil {
		t.Fatal(err)
	}
	last := seen[len(seen)-1]
	if !strings.Contains(last, "t=movie") || !strings.Contains(last, "imdbid=1160419") || !strings.Contains(last, "tmdbid=438631") {
		t.Fatalf("movie search %s", last)
	}
	s.Search(context.Background(), core.Query{Kind: core.KindTV, Text: "Show", Season: 2, Episode: 3})
	last = seen[len(seen)-1]
	if !strings.Contains(last, "t=tvsearch") || !strings.Contains(last, "season=2") || !strings.Contains(last, "ep=3") {
		t.Fatalf("tv search %s", last)
	}
}

func TestIndexerError(t *testing.T) {
	var seen []string
	srv := fake(t, &seen)
	defer srv.Close()
	s := &Source{URL: srv.URL, APIKey: "wrong"}
	if err := s.Test(context.Background()); err == nil || !strings.Contains(err.Error(), "Incorrect user credentials") {
		t.Fatalf("err = %v", err)
	}
}

func TestNewznab(t *testing.T) {
	items, err := ParseRSS([]byte(`<rss><channel><item><title>X.2020.1080p.WEB</title><guid>n1</guid>
		<enclosure url="https://nzb/get/1" length="5" type="application/x-nzb"/></item></channel></rss>`), 1, true)
	if err != nil || len(items) != 1 || items[0].Ref != "nzb+https://nzb/get/1" {
		t.Fatalf("%+v %v", items, err)
	}
}

// A remote indexer's links into the local network are dropped; its own and public ones stay.
func TestSafeLinks(t *testing.T) {
	items := []core.Item{
		{Title: "a", Ref: "torrent+https://indexer.example/dl/1.torrent"},
		{Title: "b", Ref: "torrent+http://192.168.1.1/cgi-bin/reboot"},
		{Title: "c", Ref: "magnet:?xt=urn:btih:abc"},
		{Title: "d", Ref: "nzb+http://localhost:8080/x"},
	}
	got := SafeLinks(items, "https://indexer.example/api")
	if len(got) != 2 || got[0].Title != "a" || got[1].Title != "c" {
		t.Fatalf("%+v", got)
	}
}
