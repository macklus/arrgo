package mal

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/metadata"
)

const fma = `{"id":5114,"title":"Fullmetal Alchemist: Brotherhood","main_picture":{"medium":"https://cdn.myanimelist.net/images/anime/1223/96541.jpg","large":"https://cdn.myanimelist.net/images/anime/1223/96541l.jpg"},
"alternative_titles":{"synonyms":["Hagane no Renkinjutsushi: Fullmetal Alchemist","FMA:B"],"en":"Fullmetal Alchemist: Brotherhood","ja":"鋼の錬金術師 FULLMETAL ALCHEMIST"},
"start_date":"2009-04-05","synopsis":"After a horrific alchemy experiment goes wrong...","media_type":"tv","status":"finished_airing",
"genres":[{"id":1,"name":"Action"},{"id":10,"name":"Fantasy"}],"num_episodes":4,"average_episode_duration":1440}`

const film = `{"id":9135,"title":"Fullmetal Alchemist: The Sacred Star of Milos","main_picture":{"medium":"https://cdn.myanimelist.net/m.jpg"},
"alternative_titles":{"synonyms":[],"en":"","ja":""},"start_date":"2011-07","media_type":"movie","status":"finished_airing","num_episodes":1,"average_episode_duration":6600}`

func server(t *testing.T) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-MAL-CLIENT-ID") != "cid" {
			w.WriteHeader(401)
			return
		}
		switch r.URL.Path {
		case "/anime":
			if r.URL.Query().Get("q") != "fullmetal" || r.URL.Query().Get("fields") == "" {
				t.Errorf("query %q", r.URL.RawQuery)
			}
			io.WriteString(w, `{"data":[{"node":`+fma+`},{"node":`+film+`}],"paging":{}}`)
		case "/anime/5114":
			io.WriteString(w, fma)
		default:
			w.WriteHeader(404)
			io.WriteString(w, `{"message":"","error":"not_found"}`)
		}
	}))
}

func client(url, id string) *Client {
	c := New(url, nil, func(f string) string {
		if f == "client_id" {
			return id
		}
		return ""
	})
	c.G.Interval = 0
	return c
}

func TestLookup(t *testing.T) {
	srv := server(t)
	defer srv.Close()
	res, err := client(srv.URL, "cid").Lookup(context.Background(), core.Query{Kind: core.KindTV, Text: "fullmetal"})
	if err != nil || len(res) != 1 {
		t.Fatalf("lookup %+v %v", res, err)
	}
	e := res[0]
	if e.Kind != core.KindTV || e.Title != "Fullmetal Alchemist: Brotherhood" || e.Year != 2009 || e.IDs["mal"] != "5114" {
		t.Fatalf("entity %+v", e)
	}
	if e.Extra["original_title"] != "鋼の錬金術師 FULLMETAL ALCHEMIST" || e.Extra["alt_titles"] != "鋼の錬金術師 FULLMETAL ALCHEMIST|Hagane no Renkinjutsushi: Fullmetal Alchemist|FMA:B" ||
		e.Extra["air_date"] != "2009-04-05" || e.Extra["runtime"] != "24" || e.Extra["genres"] != "Action, Fantasy" || e.Extra["status"] != "Ended" {
		t.Fatalf("extra %+v", e.Extra)
	}
	if e.ImageRefs["poster"] != "https://cdn.myanimelist.net/images/anime/1223/96541l.jpg" {
		t.Fatalf("poster %+v", e.ImageRefs)
	}
	res, _ = client(srv.URL, "cid").Lookup(context.Background(), core.Query{Kind: core.KindMovie, Text: "fullmetal"})
	if len(res) != 1 || res[0].Kind != core.KindMovie || res[0].Year != 2011 || res[0].Extra["release_date"] != "" || res[0].Extra["runtime"] != "110" {
		t.Fatalf("movie %+v", res)
	}
}

func TestGetEpisodes(t *testing.T) {
	srv := server(t)
	defer srv.Close()
	e, err := client(srv.URL, "cid").Get(context.Background(), core.KindTV, "5114")
	if err != nil || len(e.Children) != 4 {
		t.Fatalf("get %+v %v", e, err)
	}
	if ep := e.Children[3]; ep.Season != 1 || ep.Episode != 4 || ep.Extra["absolute"] != "4" || ep.Kind != core.KindTV {
		t.Fatalf("episode %+v", ep)
	}
	if _, err := client(srv.URL, "cid").Get(context.Background(), core.KindTV, "1"); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("missing: %v", err)
	}
}

func TestNotConfigured(t *testing.T) {
	srv := server(t)
	defer srv.Close()
	c := client(srv.URL, "")
	if _, err := c.Lookup(context.Background(), core.Query{Text: "x"}); !errors.Is(err, metadata.ErrNotConfigured) {
		t.Fatalf("lookup: %v", err)
	}
	if _, err := c.Get(context.Background(), core.KindTV, "5114"); !errors.Is(err, metadata.ErrNotConfigured) {
		t.Fatalf("get: %v", err)
	}
	if _, err := client(srv.URL, "wrong").Get(context.Background(), core.KindTV, "5114"); err == nil {
		t.Fatal("a wrong client id should fail")
	}
}
