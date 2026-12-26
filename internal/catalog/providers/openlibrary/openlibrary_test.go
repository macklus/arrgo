package openlibrary

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/macklus/arrgo/internal/core"
)

func TestLookupAndGet(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/search.json":
			io.WriteString(w, `{"docs":[{"key":"/works/OL893415W","title":"Dune","author_name":["Frank Herbert"],"first_publish_year":1965,"isbn":["9780441013593"],"cover_i":11}]}`)
		case "/works/OL893415W.json":
			io.WriteString(w, `{"key":"/works/OL893415W","title":"Dune","description":{"value":"Spice."},"covers":[11],"authors":[{"author":{"key":"/authors/OL79034A"}}]}`)
		case "/authors/OL79034A.json":
			io.WriteString(w, `{"name":"Frank Herbert"}`)
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	c := New(srv.URL, nil)
	c.G.Interval = 0
	res, err := c.Lookup(context.Background(), core.Query{Kind: core.KindBook, Text: "Frank Herbert - Dune"})
	if err != nil || len(res) != 1 || res[0].Extra["author"] != "Frank Herbert" || res[0].IDs["olid"] != "OL893415W" || res[0].Year != 1965 {
		t.Fatalf("lookup %+v %v", res, err)
	}
	e, err := c.Get(context.Background(), core.KindBook, "OL893415W")
	if err != nil || e.Overview != "Spice." || e.Extra["author"] != "Frank Herbert" || e.Year != 1965 || e.IDs["isbn"] != "9780441013593" {
		t.Fatalf("get %+v %v", e, err)
	}
}

// Open Library allows 1 call a second to clients without a contact e-mail: 10% below.
func TestLimitBelowOpenLibrary(t *testing.T) {
	if c := New("", nil); c.G.Interval < 1110*time.Millisecond {
		t.Fatalf("interval %s", c.G.Interval)
	}
}
