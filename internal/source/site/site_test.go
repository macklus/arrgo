package site

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/macklus/arrgo/internal/core"
)

type plain struct{}

func (plain) Do(_ context.Context, r *http.Request) (*http.Response, error) {
	return http.DefaultClient.Do(r)
}

func fakeSite(t *testing.T) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/latest":
			fmt.Fprint(w, `<html><body><table class="list">
<tr class="rel"><td><a class="name" href="/t/3">Dune.Part.Two.2024.1080p.WEB-DL-GRP</a></td><td class="size">4.2 GB</td>
  <td><a href="magnet:?xt=urn:btih:3333333333333333333333333333333333333333">m</a></td></tr>
<tr class="rel"><td><a class="name" href="/t/2">Heat.1995.1080p.BluRay-GRP</a></td><td class="size">9,1 GiB</td>
  <td><a href="/dl/2.torrent">t</a></td></tr>
<tr class="rel"><td><a class="name" href="/t/1">Old.Movie.1950.720p-GRP</a></td><td class="size">700 MB</td>
  <td><a href="magnet:?xt=urn:btih:1111111111111111111111111111111111111111">m</a></td></tr>
</table></body></html>`)
		case r.URL.Path == "/search":
			if r.URL.Query().Get("q") != "heat 1995" {
				t.Errorf("search query %q", r.URL.RawQuery)
			}
			fmt.Fprint(w, `<div class="rel"><a class="name" href="/t/2">Heat.1995.1080p.BluRay-GRP</a><a href="/dl/2.torrent">t</a></div>`)
		case strings.HasPrefix(r.URL.Path, "/t/"):
			fmt.Fprintf(w, `<p>Release %s</p><a class="get" href="/files/%s.mkv">Download</a>`, r.URL.Path[3:], r.URL.Path[3:])
		default:
			http.NotFound(w, r)
		}
	}))
}

func TestListingSearchAndCursor(t *testing.T) {
	srv := fakeSite(t)
	defer srv.Close()
	s := &Source{ID: 7, BaseURL: srv.URL, Fetch: plain{}, Layout: Layout{Latest: "/latest", Search: "/search?q={query}",
		Item: ".rel", Title: "a.name", Link: "a.name", Download: `a[href^="magnet:"], a[href$=".torrent"]`, Size: ".size"}}
	items, cur, err := s.Poll(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 3 || cur != "/t/3" {
		t.Fatalf("%d items, cursor %q", len(items), cur)
	}
	if items[0].Ref != "magnet:?xt=urn:btih:3333333333333333333333333333333333333333" || items[0].Size != 4_200_000_000 || items[0].SourceID != 7 {
		t.Errorf("first %+v", items[0])
	}
	if items[1].Ref != core.SourceRef("torrent+"+srv.URL+"/dl/2.torrent") || items[1].Size != 9*(1<<30)+(1<<30)/10 {
		t.Errorf("second %+v", items[1])
	}
	if items[1].InfoURL != srv.URL+"/t/2" || items[1].GUID != "/t/2" {
		t.Errorf("identity %+v", items[1])
	}
	// The next poll stops at the newest release already seen.
	if items, _, _ := s.Poll(context.Background(), "/t/2"); len(items) != 1 {
		t.Fatalf("after cursor: %d items", len(items))
	}
	found, err := s.Search(context.Background(), core.Query{Kind: core.KindMovie, Text: "heat", Year: 1995})
	if err != nil || len(found) != 1 || found[0].Title != "Heat.1995.1080p.BluRay-GRP" {
		t.Fatalf("search %+v %v", found, err)
	}
}

func TestDetailPagesAndNewDomain(t *testing.T) {
	old := fakeSite(t)
	old.Close() // the site moved
	moved := fakeSite(t)
	defer moved.Close()
	s := &Source{BaseURL: old.URL, Fetch: plain{}, Layout: Layout{Latest: "/latest", Item: ".rel", Link: "a.name", Download: "a.get", Detail: true}}
	if _, _, err := s.Poll(context.Background(), ""); err == nil {
		t.Fatal("the old domain should fail")
	}
	s.BaseURL = moved.URL
	items, _, err := s.Poll(context.Background(), "")
	if err != nil || len(items) != 3 {
		t.Fatalf("%+v %v", items, err)
	}
	if items[0].Ref != core.SourceRef(moved.URL+"/files/3.mkv") || items[0].Title != "Dune.Part.Two.2024.1080p.WEB-DL-GRP" {
		t.Fatalf("detail download %+v", items[0])
	}
}

func TestLayoutCheck(t *testing.T) {
	if err := (Layout{Item: ".x", Download: "a"}).Check(); err == nil {
		t.Error("no path accepted")
	}
	if err := (Layout{Latest: "/", Item: "[[", Download: "a"}).Check(); err == nil {
		t.Error("bad selector accepted")
	}
	if err := (Layout{Search: "/s?q={query}", Item: ".x", Download: "a"}).Check(); err != nil {
		t.Error(err)
	}
}
