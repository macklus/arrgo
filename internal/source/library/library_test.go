package library

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/media/parse"
	"github.com/macklus/arrgo/internal/source"
	"github.com/macklus/arrgo/internal/store"
)

type plain struct{}

func (plain) Do(_ context.Context, r *http.Request) (*http.Response, error) {
	return http.DefaultClient.Do(r)
}

func build(t *testing.T, lib, url string) core.Source {
	t.Helper()
	s, err := Type.New(source.Deps{Fetch: plain{}}, store.Component{ID: 3, Name: "lib", Config: map[string]string{"library": lib, "url": url, "formats": "epub,pdf"}})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestInternetArchive(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/advancedsearch.php":
			if r.URL.Query().Get("q") != "mediatype:texts AND (Charles Dickens Bleak House)" {
				t.Errorf("query %q", r.URL.Query().Get("q"))
			}
			json.NewEncoder(w).Encode(map[string]any{"response": map[string]any{"docs": []map[string]any{
				{"identifier": "bleakhouse00dick", "title": "Bleak House", "creator": []string{"Charles Dickens"}, "year": "1853"},
				{"identifier": "lent", "title": "Bleak House (lending)", "creator": "Charles Dickens"},
			}}})
		case "/metadata/bleakhouse00dick":
			json.NewEncoder(w).Encode(map[string]any{"metadata": map[string]any{}, "files": []map[string]any{
				{"name": "bleak.pdf", "format": "Text PDF", "size": "900"}, {"name": "bleak.epub", "format": "EPUB", "size": "500"}}})
		case "/metadata/lent":
			json.NewEncoder(w).Encode(map[string]any{"metadata": map[string]any{"access-restricted-item": "true"},
				"files": []map[string]any{{"name": "x.epub", "format": "EPUB"}}})
		}
	}))
	defer srv.Close()
	s := build(t, "internetarchive", srv.URL)
	if items, _, err := s.Poll(context.Background(), ""); err != nil || len(items) != 0 {
		t.Fatalf("libraries are not polled: %v %v", items, err)
	}
	items, err := s.Search(context.Background(), core.Query{Kind: core.KindBook, Text: "Charles Dickens Bleak House"})
	if err != nil || len(items) != 1 {
		t.Fatalf("%+v %v", items, err)
	}
	it := items[0]
	if it.Ref != core.SourceRef(srv.URL+"/download/bleakhouse00dick/bleak.epub") || it.Size != 500 || it.SourceID != 3 {
		t.Fatalf("item %+v", it)
	}
	p, ok := parse.Book(it.Title)
	if !ok || p.Author != "Charles Dickens" || p.Title != "Bleak House" || p.Year != 1853 || p.Quality != "epub" {
		t.Fatalf("title %q parsed %+v", it.Title, p)
	}
	if items, _ := s.Search(context.Background(), core.Query{Kind: core.KindMovie, Text: "x"}); len(items) != 0 {
		t.Fatal("only books are searched")
	}
}

func TestGutenberg(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"results": []map[string]any{
			{"id": 1342, "title": "Pride and Prejudice", "authors": []map[string]any{{"name": "Austen, Jane"}},
				"formats": map[string]string{"application/epub+zip": "https://g.example/1342.epub", "text/plain": "x"}},
			{"id": 9, "title": "Audio only", "authors": []map[string]any{}, "formats": map[string]string{"audio/mpeg": "x"}},
		}})
	}))
	defer srv.Close()
	items, err := build(t, "gutenberg", srv.URL).Search(context.Background(), core.Query{Kind: core.KindBook, Text: "pride"})
	if err != nil || len(items) != 1 || items[0].Title != "Jane Austen - Pride and Prejudice [epub]" || items[0].Ref != "https://g.example/1342.epub" {
		t.Fatalf("%+v %v", items, err)
	}
}
