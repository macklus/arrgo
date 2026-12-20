package deezer

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/macklus/arrgo/internal/core"
)

type memCache map[string][]byte

func (m memCache) Get(_ context.Context, k string) ([]byte, bool) { b, ok := m[k]; return b, ok }
func (m memCache) Put(_ context.Context, k string, b []byte, _ time.Duration) error {
	m[k] = b
	return nil
}

func fake(t *testing.T) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/search/album":
			if q := r.URL.Query().Get("q"); q != `artist:"Daft Punk" album:"Discovery"` {
				t.Errorf("q %q", q)
			}
			io.WriteString(w, `{"data":[{"id":302127,"title":"Discovery","cover_xl":"https://e-cdns-images.dzcdn.net/xl.jpg",
				"nb_tracks":14,"record_type":"album","artist":{"id":27,"name":"Daft Punk"},"type":"album"}],"total":1}`)
		case "/album/302127":
			io.WriteString(w, `{"id":302127,"title":"Discovery","upc":"724384960650","cover_xl":"https://e-cdns-images.dzcdn.net/xl.jpg",
				"genres":{"data":[{"id":113,"name":"Dance"},{"id":106,"name":"Electro"}]},"label":"Parlophone (France)",
				"nb_tracks":14,"release_date":"2001-03-07","record_type":"album","artist":{"id":27,"name":"Daft Punk"}}`)
		case "/album/1":
			io.WriteString(w, `{"error":{"type":"DataException","message":"no data","code":800}}`)
		case "/album/2":
			io.WriteString(w, `{"error":{"type":"Exception","message":"Quota limit exceeded","code":4}}`)
		default:
			w.WriteHeader(404)
		}
	}))
}

func TestLookupAndGet(t *testing.T) {
	srv := fake(t)
	defer srv.Close()
	c := New(srv.URL, nil, nil)
	c.G.Interval = 0
	res, err := c.Lookup(context.Background(), core.Query{Kind: core.KindMusic, Text: "Daft Punk - Discovery"})
	if err != nil || len(res) != 1 {
		t.Fatalf("lookup %+v %v", res, err)
	}
	if e := res[0]; e.IDs["deezer"] != "302127" || e.Extra["artist"] != "Daft Punk" || e.Extra["tracks"] != "14" ||
		e.Extra["type"] != "Album" || e.ImageRefs["poster"] != "https://e-cdns-images.dzcdn.net/xl.jpg" {
		t.Fatalf("search entity %+v", e)
	}
	e, err := c.Get(context.Background(), core.KindMusic, "302127")
	if err != nil || e.Year != 2001 || e.Extra["genres"] != "Dance, Electro" || e.Extra["label"] != "Parlophone (France)" || e.Title != "Discovery" {
		t.Fatalf("get %+v %v", e, err)
	}
}

func TestErrors(t *testing.T) {
	srv := fake(t)
	defer srv.Close()
	cache := memCache{}
	c := New(srv.URL, cache, nil)
	c.G.Interval = 0
	if _, err := c.Get(context.Background(), core.KindMusic, "1"); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("no data %v", err)
	}
	var ra *core.RetryAfterError
	if _, err := c.Get(context.Background(), core.KindMusic, "2"); !errors.As(err, &ra) {
		t.Fatalf("quota %v", err)
	}
	if len(cache) != 0 {
		t.Fatalf("errors were cached: %v", cache)
	}
	if _, err := c.Get(context.Background(), core.KindMusic, "abc"); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("bad id %v", err)
	}
}
