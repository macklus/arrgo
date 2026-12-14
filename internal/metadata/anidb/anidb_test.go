package anidb

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/metadata"
)

const titlesXML = `<?xml version="1.0" encoding="UTF-8"?>
<animetitles>
<anime aid="1">
<title xml:lang="x-jat" type="main">Seikai no Monshou</title>
<title xml:lang="en" type="official">Crest of the Stars</title>
<title xml:lang="ja" type="official">星界の紋章</title>
<title xml:lang="en" type="syn">Seikai no Monsho</title>
</anime>
<anime aid="4">
<title xml:lang="x-jat" type="main">Seikai no Senki</title>
<title xml:lang="en" type="official">Banner of the Stars</title>
</anime>
<anime aid="23">
<title xml:lang="x-jat" type="main">Cowboy Bebop</title>
<title xml:lang="ja" type="official">カウボーイビバップ</title>
</anime>
</animetitles>`

const animeXML = `<?xml version="1.0" encoding="UTF-8"?>
<anime id="1" restricted="false">
<type>TV Series</type>
<episodecount>13</episodecount>
<startdate>1999-01-02</startdate>
<enddate>1999-03-27</enddate>
<titles>
<title xml:lang="x-jat" type="main">Seikai no Monshou</title>
<title xml:lang="en" type="official">Crest of the Stars</title>
<title xml:lang="ja" type="official">星界の紋章</title>
</titles>
<description>* Based on the novel by http://anidb.net/cr3906 [Morioka Hiroyuki].
Jinto Lin is a boy...</description>
<picture>440.jpg</picture>
<resources>
<resource type="1"><externalentity><identifier>14</identifier></externalentity></resource>
<resource type="2"><externalentity><identifier>290</identifier></externalentity></resource>
<resource type="43"><externalentity><identifier>tt0286390</identifier></externalentity></resource>
<resource type="44"><externalentity><identifier>26209</identifier></externalentity></resource>
</resources>
<episodes>
<episode id="2"><epno type="1">2</epno><length>25</length><airdate>1999-01-09</airdate><title xml:lang="ja">Hoshi-tachi no Kizuna</title><title xml:lang="en">Bonds Between Stars</title></episode>
<episode id="1"><epno type="1">1</epno><length>25</length><airdate>1999-01-02</airdate><title xml:lang="en">Invasion</title><summary>The Abh arrive.</summary></episode>
<episode id="9"><epno type="2">S1</epno><length>5</length><title xml:lang="en">Recap</title></episode>
<episode id="7"><epno type="3">C1</epno><length>2</length><title xml:lang="en">Opening</title></episode>
</episodes>
</anime>`

type memCache struct {
	mu sync.Mutex
	m  map[string][]byte
}

func (c *memCache) Get(_ context.Context, k string) ([]byte, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	b, ok := c.m[k]
	return b, ok
}

func (c *memCache) Put(_ context.Context, k string, b []byte, _ time.Duration) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.m[k] = b
	return nil
}

func gz(s string) []byte {
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	io.WriteString(zw, s)
	zw.Close()
	return buf.Bytes()
}

type fake struct {
	srv          *httptest.Server
	dumps, calls int
}

func newFake(t *testing.T) *fake {
	f := &fake{}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/anime-titles.xml.gz":
			f.dumps++
			w.Write(gz(titlesXML))
		case "/httpapi":
			f.calls++
			q := r.URL.Query()
			if q.Get("request") != "anime" || q.Get("client") != "arrgotest" || q.Get("clientver") != "1" || q.Get("protover") != "1" {
				t.Errorf("query %q", r.URL.RawQuery)
			}
			switch q.Get("aid") {
			case "1":
				w.Write(gz(animeXML))
			case "666":
				io.WriteString(w, `<error code="500">banned</error>`)
			default:
				io.WriteString(w, `<error>Anime not found</error>`)
			}
		default:
			w.WriteHeader(404)
		}
	}))
	return f
}

func client(f *fake, cache metadata.Cache, name string) *Client {
	c := New(f.srv.URL+"/httpapi", cache, func(field string) string {
		return map[string]string{"client": name, "clientver": "1"}[field]
	})
	c.TitlesURL = f.srv.URL + "/anime-titles.xml.gz"
	c.G.Interval = 0
	return c
}

func TestLookupFromTitlesDump(t *testing.T) {
	f := newFake(t)
	defer f.srv.Close()
	c := client(f, &memCache{m: map[string][]byte{}}, "ArrgoTest")
	res, err := c.Lookup(context.Background(), core.Query{Kind: core.KindTV, Text: "Crest of the Stars"})
	if err != nil || len(res) != 1 {
		t.Fatalf("lookup %+v %v", res, err)
	}
	e := res[0]
	if e.Title != "Seikai no Monshou" || e.IDs["anidb"] != "1" || e.Kind != core.KindTV || e.Extra["original_title"] != "星界の紋章" ||
		e.Extra["alt_titles"] != "Crest of the Stars|星界の紋章|Seikai no Monsho" {
		t.Fatalf("entity %+v", e)
	}
	res, _ = c.Lookup(context.Background(), core.Query{Kind: core.KindTV, Text: "seikai"})
	if len(res) != 2 || res[0].IDs["anidb"] != "1" || res[1].IDs["anidb"] != "4" {
		t.Fatalf("prefix %+v", res)
	}
	res, _ = c.Lookup(context.Background(), core.Query{Kind: core.KindTV, Text: "bebop cowboy"})
	if len(res) != 1 || res[0].IDs["anidb"] != "23" {
		t.Fatalf("words %+v", res)
	}
	if f.dumps != 1 {
		t.Fatalf("the dump was downloaded %d times", f.dumps)
	}
	// A new client (restart) reads the dump from the cache.
	c2 := client(f, c.cache, "arrgotest")
	if _, err := c2.Lookup(context.Background(), core.Query{Text: "bebop"}); err != nil || f.dumps != 1 {
		t.Fatalf("cached dump: %v, %d downloads", err, f.dumps)
	}
}

func TestGetEpisodesAndCache(t *testing.T) {
	f := newFake(t)
	defer f.srv.Close()
	c := client(f, &memCache{m: map[string][]byte{}}, "arrgotest")
	e, err := c.Get(context.Background(), core.KindTV, "1")
	if err != nil {
		t.Fatal(err)
	}
	if e.Kind != core.KindTV || e.Title != "Seikai no Monshou" || e.Year != 1999 || e.IDs["anidb"] != "1" || e.IDs["mal"] != "290" ||
		e.IDs["imdb"] != "tt0286390" || e.IDs["tmdb"] != "26209" {
		t.Fatalf("entity %+v", e)
	}
	if e.ImageRefs["poster"] != ImageBase+"440.jpg" || e.Extra["status"] != "Ended" || e.Extra["runtime"] != "25" ||
		e.Extra["air_date"] != "1999-01-02" || e.Overview != "* Based on the novel by Morioka Hiroyuki.\nJinto Lin is a boy..." {
		t.Fatalf("details %+v %+v", e.Extra, e.Overview)
	}
	if len(e.Children) != 3 {
		t.Fatalf("children %+v", e.Children)
	}
	ep := e.Children[0]
	if ep.Season != 1 || ep.Episode != 1 || ep.Title != "Invasion" || ep.Overview != "The Abh arrive." || ep.Extra["absolute"] != "1" || ep.Extra["air_date"] != "1999-01-02" || ep.Year != 1999 {
		t.Fatalf("episode %+v", ep)
	}
	if e.Children[1].Title != "Bonds Between Stars" || e.Children[2].Season != 0 || e.Children[2].Episode != 1 {
		t.Fatalf("order %+v", e.Children)
	}
	if _, err := c.Get(context.Background(), core.KindTV, "1"); err != nil || f.calls != 1 {
		t.Fatalf("second get should be cached: %v, %d calls", err, f.calls)
	}
}

func TestErrors(t *testing.T) {
	f := newFake(t)
	defer f.srv.Close()
	cache := &memCache{m: map[string][]byte{}}
	c := client(f, cache, "arrgotest")
	if _, err := c.Get(context.Background(), core.KindTV, "2"); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("not found: %v", err)
	}
	var ra *core.RetryAfterError
	if _, err := c.Get(context.Background(), core.KindTV, "666"); !errors.As(err, &ra) {
		t.Fatalf("banned: %v", err)
	}
	if len(cache.m) != 0 {
		t.Fatalf("errors must not be cached: %v", cache.m)
	}
	nc := client(f, nil, "")
	if _, err := nc.Get(context.Background(), core.KindTV, "1"); !errors.Is(err, metadata.ErrNotConfigured) {
		t.Fatalf("get: %v", err)
	}
	if _, err := nc.Lookup(context.Background(), core.Query{Text: "x"}); !errors.Is(err, metadata.ErrNotConfigured) {
		t.Fatalf("lookup: %v", err)
	}
}
