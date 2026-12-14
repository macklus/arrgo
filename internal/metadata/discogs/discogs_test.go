package discogs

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

func fake(t *testing.T) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Discogs token=secret" {
			t.Errorf("authorization %q", got)
		}
		switch r.URL.Path {
		case "/database/search":
			q := r.URL.Query()
			if q.Get("artist") != "Radiohead" || q.Get("release_title") != "OK Computer" {
				t.Errorf("query %v", q)
			}
			if q.Get("type") == "master" {
				io.WriteString(w, `{"pagination":{"items":2},"results":[
					{"id":21491,"type":"master","master_id":21491,"title":"Radiohead - OK Computer","year":"1997",
					 "cover_image":"https://i.discogs.com/ok.jpg","genre":["Electronic","Rock"],"style":["Alternative Rock"],
					 "label":["Parlophone","EMI"],"catno":"NODATA 02","format":["CD","Album"]},
					{"id":999,"type":"release","master_id":21491,"title":"Radiohead - OK Computer","year":"1997"}]}`)
				return
			}
			io.WriteString(w, `{"results":[]}`)
		case "/masters/21491":
			io.WriteString(w, `{"id":21491,"main_release":4950798,"title":"OK Computer","year":1997,
				"artists":[{"name":"Radiohead","join":""}],"genres":["Electronic","Rock"],"styles":["Alternative Rock"],
				"images":[{"type":"secondary","uri":"https://i.discogs.com/back.jpg"},{"type":"primary","uri":"https://i.discogs.com/front.jpg"}],
				"tracklist":[{"position":"","type_":"heading","title":"Side A"},{"position":"1","type_":"track","title":"Airbag"},{"position":"2","type_":"track","title":"Paranoid Android"}]}`)
		case "/releases/4950798":
			io.WriteString(w, `{"id":4950798,"title":"OK Computer","year":1997,
				"labels":[{"name":"Parlophone","catno":"7243 8 55229 2 5"}],"formats":[{"name":"CD","qty":"1","descriptions":["Album"]}]}`)
		case "/releases/77":
			io.WriteString(w, `{"id":77,"title":"Demo","year":2001,"artists":[{"name":"Foo (2)","join":"&"},{"name":"Bar"}],
				"formats":[{"name":"Vinyl","qty":"2","descriptions":["12\"","EP"]}],"tracklist":[{"type_":"track"}]}`)
		default:
			w.WriteHeader(404)
		}
	}))
}

func client(url, token string) *Client {
	c := New(url, nil, func(f string) string {
		if f == "token" {
			return token
		}
		return ""
	})
	c.G.Interval = 0
	return c
}

func TestLookup(t *testing.T) {
	srv := fake(t)
	defer srv.Close()
	res, err := client(srv.URL, "secret").Lookup(context.Background(), core.Query{Kind: core.KindMusic, Text: "Radiohead - OK Computer"})
	if err != nil || len(res) != 1 {
		t.Fatalf("lookup %+v %v", res, err)
	}
	e := res[0]
	if e.Title != "OK Computer" || e.Year != 1997 || e.IDs["discogs"] != "m21491" || e.Extra["artist"] != "Radiohead" ||
		e.Extra["genres"] != "Electronic, Rock, Alternative Rock" || e.Extra["label"] != "Parlophone" ||
		e.Extra["catno"] != "NODATA 02" || e.Extra["type"] != "Album" || e.ImageRefs["poster"] != "https://i.discogs.com/ok.jpg" {
		t.Fatalf("entity %+v", e)
	}
	if e.Extra["tags"] != "" {
		t.Fatal("tags must stay empty")
	}
}

func TestGet(t *testing.T) {
	srv := fake(t)
	defer srv.Close()
	c := client(srv.URL, "secret")
	e, err := c.Get(context.Background(), core.KindMusic, "m21491")
	if err != nil {
		t.Fatal(err)
	}
	if e.Title != "OK Computer" || e.Extra["tracks"] != "2" || e.ImageRefs["poster"] != "https://i.discogs.com/front.jpg" ||
		e.Extra["label"] != "Parlophone" || e.Extra["catno"] != "7243 8 55229 2 5" || e.Extra["type"] != "Album" {
		t.Fatalf("master %+v", e)
	}
	e, err = c.Get(context.Background(), core.KindMusic, "r77")
	if err != nil || e.IDs["discogs"] != "r77" || e.Extra["artist"] != "Foo & Bar" || e.Extra["type"] != "EP" || e.Extra["discs"] != "2" {
		t.Fatalf("release %+v %v", e, err)
	}
	if _, err := c.Get(context.Background(), core.KindMusic, "m1"); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("missing %v", err)
	}
}

func TestNotConfigured(t *testing.T) {
	c := client("http://127.0.0.1:1", "")
	if _, err := c.Lookup(context.Background(), core.Query{Text: "x"}); !errors.Is(err, metadata.ErrNotConfigured) {
		t.Fatalf("lookup %v", err)
	}
	if _, err := c.Get(context.Background(), core.KindMusic, "m1"); !errors.Is(err, metadata.ErrNotConfigured) {
		t.Fatalf("get %v", err)
	}
}
