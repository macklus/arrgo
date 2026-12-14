package lastfm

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

const okComputer = `{"album":{"name":"OK Computer","artist":"Radiohead","mbid":"0b6b4ba0-d36f-47bd-b4ea-6a5b91842d29",
	"url":"https://www.last.fm/music/Radiohead/OK+Computer",
	"image":[{"size":"small","#text":"https://lastfm.freetls.fastly.net/i/u/34s/a.png"},
	         {"size":"extralarge","#text":"https://lastfm.freetls.fastly.net/i/u/300x300/a.png"},
	         {"size":"mega","#text":""}],
	"listeners":"2081423","playcount":"98123456",
	"tags":{"tag":[{"name":"alternative"},{"name":"rock"},{"name":"90s"},{"name":"britpop"},{"name":"electronic"},{"name":"experimental"}]},
	"wiki":{"published":"10 Feb 2006","summary":"OK Computer is the third album by &quot;Radiohead&quot;. <a href=\"http://www.last.fm/music/Radiohead/OK+Computer\">Read more on Last.fm</a>.",
	"content":"long"}}}`

func fake(t *testing.T) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("api_key") != "k" || q.Get("method") != "album.getinfo" || q.Get("format") != "json" {
			t.Errorf("query %v", q)
		}
		switch {
		case q.Get("artist") == "Radiohead" && q.Get("album") == "OK Computer":
			io.WriteString(w, okComputer)
		case q.Get("mbid") == "rg1":
			io.WriteString(w, `{"album":{"listeners":"5","playcount":"9","tags":"","image":[{"size":"extralarge","#text":"https://lastfm.freetls.fastly.net/i/u/300x300/2a96cbd8b46e442fc41c2b86b821562f.png"}]}}`)
		default:
			io.WriteString(w, `{"error":6,"message":"Album not found","links":[]}`)
		}
	}))
}

func client(url, key string) *Client {
	c := New(url, nil, func(string) string { return key })
	c.G.Interval = 0
	return c
}

func TestEnrichFillsOnlyMissing(t *testing.T) {
	srv := fake(t)
	defer srv.Close()
	e := &core.Entity{Kind: core.KindMusic, Title: "OK Computer", Extra: map[string]string{"artist": "Radiohead", "genres": "Rock"}}
	if err := client(srv.URL, "k").Enrich(context.Background(), e); err != nil {
		t.Fatal(err)
	}
	if e.Extra["genres"] != "Rock" || e.Extra["lastfm_listeners"] != "2081423" || e.Extra["lastfm_playcount"] != "98123456" ||
		e.Extra["bio"] != `OK Computer is the third album by "Radiohead".` ||
		e.ImageRefs["poster"] != "https://lastfm.freetls.fastly.net/i/u/300x300/a.png" {
		t.Fatalf("entity %+v", e)
	}
	e = &core.Entity{Kind: core.KindMusic, Title: "OK Computer", Extra: map[string]string{"artist": "Radiohead"}, ImageRefs: map[string]string{"poster": "mine"}}
	client(srv.URL, "k").Enrich(context.Background(), e)
	if e.Extra["genres"] != "alternative, rock, 90s, britpop, electronic" || e.ImageRefs["poster"] != "mine" {
		t.Fatalf("entity %+v", e)
	}
}

func TestEnrichByMBID(t *testing.T) {
	srv := fake(t)
	defer srv.Close()
	e := &core.Entity{Kind: core.KindMusic, IDs: map[string]string{"mbid": "rg1"}}
	if err := client(srv.URL, "k").Enrich(context.Background(), e); err != nil {
		t.Fatal(err)
	}
	if e.Extra["lastfm_listeners"] != "5" || e.ImageRefs["poster"] != "" || e.Extra["genres"] != "" {
		t.Fatalf("entity %+v", e)
	}
	// Not found is not an error.
	e = &core.Entity{Kind: core.KindMusic, Title: "Nope", Extra: map[string]string{"artist": "Nobody"}}
	if err := client(srv.URL, "k").Enrich(context.Background(), e); err != nil || len(e.Extra) != 1 {
		t.Fatalf("not found %+v %v", e, err)
	}
}

func TestSkipAndNotConfigured(t *testing.T) {
	c := client("http://127.0.0.1:1", "")
	if err := c.Enrich(context.Background(), &core.Entity{Kind: core.KindMusic, Title: "Only a title"}); err != nil {
		t.Fatalf("skip %v", err)
	}
	e := &core.Entity{Kind: core.KindMusic, IDs: map[string]string{"mbid": "x"}}
	if err := c.Enrich(context.Background(), e); !errors.Is(err, metadata.ErrNotConfigured) {
		t.Fatalf("creds %v", err)
	}
}
