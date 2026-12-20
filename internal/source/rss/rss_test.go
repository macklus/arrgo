package rss

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/kit/fetch"
)

func TestPoll(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `<rss><channel><item><title>A.2020.1080p.WEB</title><link>magnet:?xt=urn:btih:1</link>
			<pubDate>Mon, 02 Jan 2023 10:00:00 +0000</pubDate></item></channel></rss>`)
	}))
	defer srv.Close()
	s := &Source{ID: 1, URL: srv.URL, Fetch: &fetch.Client{}}
	items, cur, err := s.Poll(context.Background(), "")
	if err != nil || len(items) != 1 || items[0].Ref != "magnet:?xt=urn:btih:1" || cur == "" {
		t.Fatalf("%+v %s %v", items, cur, err)
	}
	if _, err := s.Search(context.Background(), core0()); err == nil {
		t.Fatal("search is unsupported")
	}
}

func core0() core.Query { return core.Query{} }
