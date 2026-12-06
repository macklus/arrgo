package musicbrainz

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/metadata"
)

func TestLookupAndGet(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Header.Get("User-Agent"), "arrgo/") {
			t.Errorf("user agent %q", r.Header.Get("User-Agent"))
		}
		switch r.URL.Path {
		case "/release-group":
			if !strings.Contains(r.URL.Query().Get("query"), `artist:"Radiohead"`) {
				t.Errorf("query %q", r.URL.Query().Get("query"))
			}
			io.WriteString(w, `{"release-groups":[{"id":"rg1","title":"OK Computer","first-release-date":"1997-05-21","primary-type":"Album",
				"artist-credit":[{"name":"Radiohead","artist":{"id":"a1","name":"Radiohead"}}]}]}`)
		case "/release-group/rg1":
			io.WriteString(w, `{"id":"rg1","title":"OK Computer","first-release-date":"1997-05-21",
				"artist-credit":[{"name":"Radiohead","artist":{"id":"a1"}}],"releases":[{"id":"r1","status":"Official"}]}`)
		case "/release/r1":
			io.WriteString(w, `{"media":[{"track-count":12}]}`)
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	c := New(srv.URL, nil)
	c.G = &metadata.JSONGetter{Name: "musicbrainz"} // no rate limit in tests
	res, err := c.Lookup(context.Background(), core.Query{Kind: core.KindMusic, Text: "Radiohead - OK Computer"})
	if err != nil || len(res) != 1 || res[0].Extra["artist"] != "Radiohead" || res[0].Year != 1997 || res[0].IDs["mbid"] != "rg1" {
		t.Fatalf("lookup %+v %v", res, err)
	}
	e, err := c.Get(context.Background(), core.KindMusic, "rg1")
	if err != nil || e.Extra["tracks"] != "12" {
		t.Fatalf("get %+v %v", e, err)
	}
}
