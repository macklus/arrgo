package anilist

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

const cowboy = `{"id":1,"idMal":1,"format":"TV","status":"FINISHED","episodes":3,"duration":24,"genres":["Action","Sci-Fi"],
"synonyms":["CB"],"title":{"romaji":"Cowboy Bebop","english":"Cowboy Bebop","native":"カウボーイビバップ"},
"description":"In the year 2071,<br> humanity has <i>colonized</i> several planets.","startDate":{"year":1998,"month":4,"day":3},
"coverImage":{"extraLarge":"https://img.anili.st/xl/1.jpg","large":"https://img.anili.st/l/1.jpg"},"bannerImage":"https://img.anili.st/b/1.jpg"}`

const movie = `{"id":5,"idMal":5,"format":"MOVIE","status":"FINISHED","episodes":1,"duration":115,"genres":["Action"],"synonyms":[],
"title":{"romaji":"Cowboy Bebop: Tengoku no Tobira","english":"Cowboy Bebop: The Movie","native":null},
"description":"","startDate":{"year":2001,"month":9,"day":1},"coverImage":{"extraLarge":"","large":"https://img.anili.st/l/5.jpg"},"bannerImage":null}`

func server(t *testing.T) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("request %s %q", r.Method, r.Header.Get("Content-Type"))
		}
		var body struct {
			Query     string         `json:"query"`
			Variables map[string]any `json:"variables"`
		}
		b, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(b, &body); err != nil {
			t.Fatal(err)
		}
		switch {
		case strings.Contains(body.Query, "Page"):
			if body.Variables["search"] != "cowboy bebop" {
				t.Errorf("variables %v", body.Variables)
			}
			io.WriteString(w, `{"data":{"Page":{"media":[`+cowboy+`,`+movie+`]}}}`)
		case body.Variables["id"] == float64(1):
			io.WriteString(w, `{"data":{"Media":`+cowboy+`}}`)
		default:
			w.WriteHeader(404)
			io.WriteString(w, `{"errors":[{"message":"Not Found.","status":404}],"data":{"Media":null}}`)
		}
	}))
}

func client(url string) *Client {
	c := New(url, nil, nil)
	c.G = &metadata.JSONGetter{Name: Info.Name}
	return c
}

func TestLookup(t *testing.T) {
	srv := server(t)
	defer srv.Close()
	res, err := client(srv.URL).Lookup(context.Background(), core.Query{Kind: core.KindTV, Text: "cowboy bebop"})
	if err != nil || len(res) != 1 {
		t.Fatalf("lookup %+v %v", res, err)
	}
	e := res[0]
	if e.Kind != core.KindTV || e.Title != "Cowboy Bebop" || e.Year != 1998 || e.IDs["anilist"] != "1" || e.IDs["mal"] != "1" {
		t.Fatalf("entity %+v", e)
	}
	if e.Extra["original_title"] != "カウボーイビバップ" || e.Extra["alt_titles"] != "カウボーイビバップ|CB" || e.Extra["air_date"] != "1998-04-03" ||
		e.Extra["genres"] != "Action, Sci-Fi" || e.Extra["runtime"] != "24" || e.Extra["status"] != "Ended" {
		t.Fatalf("extra %+v", e.Extra)
	}
	if e.Overview != "In the year 2071,\n humanity has colonized several planets." || e.ImageRefs["poster"] != "https://img.anili.st/xl/1.jpg" || e.ImageRefs["fanart"] != "https://img.anili.st/b/1.jpg" {
		t.Fatalf("overview/images %+v", e)
	}
	res, _ = client(srv.URL).Lookup(context.Background(), core.Query{Kind: core.KindMovie, Text: "cowboy bebop"})
	if len(res) != 1 || res[0].Kind != core.KindMovie || res[0].IDs["anilist"] != "5" || res[0].Extra["release_date"] != "2001-09-01" ||
		res[0].ImageRefs["poster"] != "https://img.anili.st/l/5.jpg" {
		t.Fatalf("movie %+v", res)
	}
}

func TestGetEpisodes(t *testing.T) {
	srv := server(t)
	defer srv.Close()
	e, err := client(srv.URL).Get(context.Background(), core.KindTV, "1")
	if err != nil || len(e.Children) != 3 {
		t.Fatalf("get %+v %v", e, err)
	}
	ep := e.Children[2]
	if ep.Kind != core.KindTV || ep.Season != 1 || ep.Episode != 3 || ep.Extra["absolute"] != "3" {
		t.Fatalf("episode %+v", ep)
	}
	if _, err := client(srv.URL).Get(context.Background(), core.KindTV, "2"); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("missing: %v", err)
	}
}
