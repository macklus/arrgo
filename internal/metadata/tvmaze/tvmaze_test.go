package tvmaze

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/metadata"
)

const searchJSON = `[{"score":0.9,"show":{"id":82,"name":"Game of Thrones","language":"English","genres":["Drama","Fantasy"],
"status":"Ended","runtime":60,"averageRuntime":61,"premiered":"2011-04-17","summary":"<p>Based on the <b>bestselling</b> book series.</p>",
"externals":{"tvrage":24493,"thetvdb":121361,"imdb":"tt0944947"},
"image":{"medium":"https://static.tvmaze.com/m/1.jpg","original":"https://static.tvmaze.com/o/1.jpg"}}},
{"score":0.5,"show":{"id":99,"name":"Game of Thrones Recap","premiered":"2015-01-01","externals":{"thetvdb":null,"imdb":null},"image":null}}]`

const showJSON = `{"id":82,"name":"Game of Thrones","status":"Ended","premiered":"2011-04-17","externals":{"thetvdb":121361,"imdb":"tt0944947"},
"_embedded":{"episodes":[
{"id":4952,"name":"Winter is Coming","season":1,"number":1,"airdate":"2011-04-17","summary":"<p>Lord Stark &amp; family.</p>"},
{"id":4953,"name":"The Kingsroad","season":1,"number":2,"airdate":"2011-04-24","summary":null},
{"id":9999,"name":"Special","season":1,"number":null,"airdate":"2011-05-01"}]}}`

func server(t *testing.T) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/search/shows":
			if r.URL.Query().Get("q") != "game of thrones" {
				t.Errorf("q %q", r.URL.Query().Get("q"))
			}
			io.WriteString(w, searchJSON)
		case "/shows/82":
			if r.URL.Query().Get("embed") != "episodes" {
				t.Errorf("embed %q", r.URL.RawQuery)
			}
			io.WriteString(w, showJSON)
		case "/lookup/shows":
			if r.URL.Query().Get("imdb") != "tt0944947" {
				w.WriteHeader(404)
				return
			}
			io.WriteString(w, showJSON)
		default:
			w.WriteHeader(404)
		}
	}))
}

func client(url string) *Client {
	c := New(url, nil, nil)
	c.G = &metadata.JSONGetter{Name: Info.Name} // no rate limit in tests
	return c
}

func TestLookup(t *testing.T) {
	srv := server(t)
	defer srv.Close()
	res, err := client(srv.URL).Lookup(context.Background(), core.Query{Kind: core.KindTV, Text: "game of thrones"})
	if err != nil || len(res) != 2 {
		t.Fatalf("lookup %+v %v", res, err)
	}
	e := res[0]
	if e.Title != "Game of Thrones" || e.Year != 2011 || e.IDs["tvmaze"] != "82" || e.IDs["imdb"] != "tt0944947" || e.IDs["tvdb"] != "121361" {
		t.Fatalf("entity %+v", e)
	}
	if e.Overview != "Based on the bestselling book series." || e.ImageRefs["poster"] != "https://static.tvmaze.com/o/1.jpg" {
		t.Fatalf("overview/poster %+v", e)
	}
	if e.Extra["genres"] != "Drama, Fantasy" || e.Extra["runtime"] != "61" || e.Extra["status"] != "Ended" || e.Extra["air_date"] != "2011-04-17" {
		t.Fatalf("extra %+v", e.Extra)
	}
	if _, ok := res[1].IDs["imdb"]; ok || res[1].ImageRefs != nil {
		t.Fatalf("null externals %+v", res[1])
	}
	res, _ = client(srv.URL).Lookup(context.Background(), core.Query{Kind: core.KindTV, Text: "game of thrones", Year: 2015})
	if len(res) != 1 || res[0].IDs["tvmaze"] != "99" {
		t.Fatalf("year filter %+v", res)
	}
	res, err = client(srv.URL).Lookup(context.Background(), core.Query{Kind: core.KindTV, Text: "imdb:tt0944947"})
	if err != nil || len(res) != 1 || res[0].IDs["tvmaze"] != "82" {
		t.Fatalf("imdb lookup %+v %v", res, err)
	}
	if res, _ := client(srv.URL).Lookup(context.Background(), core.Query{Kind: core.KindMovie, Text: "x"}); res != nil {
		t.Fatalf("movies are not served: %+v", res)
	}
}

func TestGetEpisodes(t *testing.T) {
	srv := server(t)
	defer srv.Close()
	e, err := client(srv.URL).Get(context.Background(), core.KindTV, "82")
	if err != nil || len(e.Children) != 2 {
		t.Fatalf("get %+v %v", e, err)
	}
	ep := e.Children[0]
	if ep.Kind != core.KindTV || ep.Season != 1 || ep.Episode != 1 || ep.Title != "Winter is Coming" || ep.Year != 2011 ||
		ep.Overview != "Lord Stark & family." || ep.Extra["air_date"] != "2011-04-17" {
		t.Fatalf("episode %+v", ep)
	}
	if e.Children[1].Extra["absolute"] != "2" {
		t.Fatalf("absolute %+v", e.Children[1])
	}
	if _, err := client(srv.URL).Get(context.Background(), core.KindTV, "1"); err == nil {
		t.Fatal("missing show should fail")
	}
}
