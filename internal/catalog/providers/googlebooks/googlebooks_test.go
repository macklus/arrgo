package googlebooks

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/macklus/arrgo/internal/core"
)

const duneVolume = `{"kind":"books#volume","id":"B1hSG45JCX4C","volumeInfo":{"title":"Dune","authors":["Frank Herbert"],"publisher":"Penguin","publishedDate":"2005-08-02","description":"<p>Set on the desert planet <b>Arrakis</b>.</p>","industryIdentifiers":[{"type":"ISBN_10","identifier":"0441013597"},{"type":"ISBN_13","identifier":"9780441013593"}],"pageCount":896,"categories":["Fiction / Science Fiction / General"],"imageLinks":{"smallThumbnail":"http://books.google.com/books/content?id=B1hSG45JCX4C&zoom=5","thumbnail":"http://books.google.com/books/content?id=B1hSG45JCX4C&zoom=1"},"language":"en"}}`

func server(t *testing.T, seen *[]*http.Request) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*seen = append(*seen, r)
		switch r.URL.Path {
		case "/volumes":
			io.WriteString(w, `{"kind":"books#volumes","totalItems":1,"items":[`+duneVolume+`]}`)
		case "/volumes/B1hSG45JCX4C":
			io.WriteString(w, duneVolume)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestLookupAndGet(t *testing.T) {
	var seen []*http.Request
	srv := server(t, &seen)
	c := New(srv.URL, nil, func(string) string { return "" })
	c.G.Interval = 0
	res, err := c.Lookup(context.Background(), core.Query{Kind: core.KindBook, Text: "Frank Herbert - Dune"})
	if err != nil || len(res) != 1 {
		t.Fatalf("lookup %+v %v", res, err)
	}
	if q := seen[0].URL.Query(); q.Get("q") != "intitle:Dune inauthor:Frank Herbert" || q.Has("key") {
		t.Fatalf("query %v", q)
	}
	e := res[0]
	if e.Title != "Dune" || e.Year != 2005 || e.Extra["author"] != "Frank Herbert" || e.IDs["isbn"] != "9780441013593" ||
		e.IDs["googlebooks"] != "B1hSG45JCX4C" || e.Extra["pages"] != "896" || e.Extra["genres"] != "Fiction, Science Fiction" ||
		e.Extra["language"] != "en" || e.Overview != "Set on the desert planet Arrakis." ||
		e.ImageRefs["poster"] != "https://books.google.com/books/content?id=B1hSG45JCX4C&zoom=1" {
		t.Fatalf("entity %+v", e)
	}
	g, err := c.Get(context.Background(), core.KindBook, "B1hSG45JCX4C")
	if err != nil || g.Title != "Dune" || g.Extra["publisher"] != "Penguin" {
		t.Fatalf("get %+v %v", g, err)
	}
}

func TestKeySentWhenSet(t *testing.T) {
	var seen []*http.Request
	srv := server(t, &seen)
	c := New(srv.URL, nil, func(f string) string {
		if f == "api_key" {
			return "secret"
		}
		return ""
	})
	c.G.Interval = 0
	if _, err := c.Get(context.Background(), core.KindBook, "B1hSG45JCX4C"); err != nil {
		t.Fatal(err)
	}
	if got := seen[0].URL.Query().Get("key"); got != "secret" {
		t.Fatalf("key %q", got)
	}
}
