package hardcover

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/metadata"
)

const searchResp = `{"data":{"search":{"results":{"found":1,"hits":[{"document":{"id":"312460","title":"Dune","author_names":["Frank Herbert"],"release_year":1965,"description":"Spice.","isbns":["0441013597","9780441013593"],"image":{"url":"https://assets.hardcover.app/edition/1/dune.jpg"},"featured_series":{"position":1,"series":{"name":"Dune"}},"genres":["Science fiction","Fiction"],"pages":658,"alternative_titles":["Dune (Dune Chronicles #1)"]}}]}}}}`

const bookResp = `{"data":{"books":[{"id":312460,"title":"Dune","subtitle":null,"description":"Spice.","release_year":1965,"pages":null,"alternative_titles":["Duna"],"cached_tags":{"Genre":[{"tag":"Science fiction","count":10},{"tag":"Classics","count":4}],"Mood":[{"tag":"adventurous"}]},"image":{"url":"https://assets.hardcover.app/edition/1/dune.jpg"},"contributions":[{"contribution":null,"author":{"name":"Frank Herbert"}}],"book_series":[{"position":null,"featured":false,"series":{"name":"Dune Saga"}},{"position":1,"featured":true,"series":{"name":"Dune"}}],"default_physical_edition":{"isbn_13":"9780441013593","isbn_10":"0441013597","pages":658,"publisher":{"name":"Ace"},"language":{"code2":"en"}},"default_ebook_edition":null}]}}`

func fake(t *testing.T, auth *string) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*auth = r.Header.Get("Authorization")
		var body struct {
			Query     string         `json:"query"`
			Variables map[string]any `json:"variables"`
		}
		if r.Method != http.MethodPost || json.NewDecoder(r.Body).Decode(&body) != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		switch {
		case strings.Contains(body.Query, "search(") && body.Variables["q"] == "Dune Frank Herbert":
			io.WriteString(w, searchResp)
		case strings.Contains(body.Query, "books(") && body.Variables["id"] == float64(312460):
			io.WriteString(w, bookResp)
		default:
			io.WriteString(w, `{"errors":[{"message":"unexpected query"}]}`)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func token(v string) metadata.Creds {
	return func(f string) string {
		if f == "token" {
			return v
		}
		return ""
	}
}

func TestLookupAndGet(t *testing.T) {
	var auth string
	srv := fake(t, &auth)
	c := New(srv.URL, nil, token("abc"))
	c.G.Interval = 0
	res, err := c.Lookup(context.Background(), core.Query{Kind: core.KindBook, Text: "Frank Herbert - Dune"})
	if err != nil || len(res) != 1 {
		t.Fatalf("lookup %+v %v", res, err)
	}
	if auth != "Bearer abc" {
		t.Fatalf("authorization %q", auth)
	}
	e := res[0]
	if e.Title != "Dune" || e.Year != 1965 || e.Extra["author"] != "Frank Herbert" || e.IDs["isbn"] != "9780441013593" ||
		e.IDs["hardcover"] != "312460" || e.Extra["series"] != "Dune" || e.Extra["series_position"] != "1" ||
		e.Extra["genres"] != "Science fiction, Fiction" || e.ImageRefs["poster"] == "" {
		t.Fatalf("entity %+v", e)
	}
	g, err := c.Get(context.Background(), core.KindBook, "312460")
	if err != nil {
		t.Fatal(err)
	}
	if g.Title != "Dune" || g.Extra["author"] != "Frank Herbert" || g.Extra["series"] != "Dune" || g.Extra["series_position"] != "1" ||
		g.IDs["isbn"] != "9780441013593" || g.Extra["pages"] != "658" || g.Extra["publisher"] != "Ace" ||
		g.Extra["language"] != "en" || g.Extra["genres"] != "Science fiction, Classics" || g.Extra["alt_titles"] != "Duna" {
		t.Fatalf("get %+v", g)
	}
}

func TestBearerPrefixNotDoubled(t *testing.T) {
	var auth string
	srv := fake(t, &auth)
	c := New(srv.URL, nil, token("Bearer xyz"))
	c.G.Interval = 0
	if _, err := c.Get(context.Background(), core.KindBook, "312460"); err != nil {
		t.Fatal(err)
	}
	if auth != "Bearer xyz" {
		t.Fatalf("authorization %q", auth)
	}
}

func TestGraphQLError(t *testing.T) {
	var auth string
	srv := fake(t, &auth)
	c := New(srv.URL, nil, token("abc"))
	c.G.Interval = 0
	if _, err := c.Get(context.Background(), core.KindBook, "1"); err == nil || !strings.Contains(err.Error(), "unexpected query") {
		t.Fatalf("err %v", err)
	}
}

func TestNotConfigured(t *testing.T) {
	c := New("http://127.0.0.1:1", nil, token(""))
	if _, err := c.Lookup(context.Background(), core.Query{Kind: core.KindBook, Text: "Dune"}); !errors.Is(err, metadata.ErrNotConfigured) {
		t.Fatalf("lookup err %v", err)
	}
	if _, err := c.Get(context.Background(), core.KindBook, "1"); !errors.Is(err, metadata.ErrNotConfigured) {
		t.Fatalf("get err %v", err)
	}
}
