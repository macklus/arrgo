package theaudiodb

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

func fake(t *testing.T, calls *[]string) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*calls = append(*calls, r.URL.Path)
		q := r.URL.Query()
		switch r.URL.Path {
		case "/k9/album-mb.php":
			if q.Get("i") != "rg1" {
				io.WriteString(w, `{"album":null}`)
				return
			}
			io.WriteString(w, `{"album":[{"idAlbum":"2115888","strAlbum":"Homework","strArtist":"Daft Punk","intYearReleased":"1997",
				"strGenre":"House","strStyle":"Electronic","strLabel":"Virgin",
				"strAlbumThumb":"https://r2.theaudiodb.com/images/media/album/thumb/homework.jpg",
				"strAlbumCDart":"https://r2.theaudiodb.com/images/media/album/cdart/homework.png",
				"strDescriptionEN":"Homework is the debut studio album by French duo Daft Punk.",
				"strMusicBrainzID":"rg1","strMusicBrainzArtistID":"a1"}]}`)
		case "/k9/searchalbum.php":
			if q.Get("s") != "Daft Punk" || q.Get("a") != "Homework" {
				t.Errorf("search %v", q)
			}
			io.WriteString(w, `{"album":[{"strAlbumThumb":"https://r2.theaudiodb.com/x.jpg","strGenre":"House","strMusicBrainzID":"rg1"}]}`)
		case "/k9/artist-mb.php":
			io.WriteString(w, `{"artists":[{"strArtist":"Daft Punk","strArtistFanart":"https://r2.theaudiodb.com/images/media/artist/fanart/dp.jpg"}]}`)
		default:
			w.WriteHeader(404)
		}
	}))
}

func client(url, key string) *Client {
	c := New(url, nil, func(string) string { return key })
	c.G.Interval = 0
	return c
}

func TestEnrichByMBID(t *testing.T) {
	var calls []string
	srv := fake(t, &calls)
	defer srv.Close()
	e := &core.Entity{Kind: core.KindMusic, Title: "Homework", IDs: map[string]string{"mbid": "rg1"},
		Extra:     map[string]string{"artist": "Daft Punk", "artist_mbid": "a1", "genres": "French House"},
		ImageRefs: map[string]string{"poster": "https://coverartarchive.org/release-group/rg1/front-250"}}
	if err := client(srv.URL, "k9").Enrich(context.Background(), e); err != nil {
		t.Fatal(err)
	}
	if e.ImageRefs["poster"] != "https://coverartarchive.org/release-group/rg1/front-250" ||
		e.ImageRefs["clearart"] != "https://r2.theaudiodb.com/images/media/album/cdart/homework.png" ||
		e.ImageRefs["thumb"] != "https://r2.theaudiodb.com/images/media/album/thumb/homework.jpg/small" ||
		e.ImageRefs["fanart"] != "https://r2.theaudiodb.com/images/media/artist/fanart/dp.jpg" ||
		e.Extra["genres"] != "French House" || e.Extra["bio"] == "" || e.Extra["label"] != "Virgin" {
		t.Fatalf("entity %+v", e)
	}
	if len(calls) != 2 {
		t.Fatalf("calls %v", calls)
	}
}

func TestEnrichBySearchAndSkips(t *testing.T) {
	var calls []string
	srv := fake(t, &calls)
	defer srv.Close()
	c := client(srv.URL, "k9")
	e := &core.Entity{Kind: core.KindMusic, Title: "Homework", Extra: map[string]string{"artist": "Daft Punk"}, ImageRefs: map[string]string{"fanart": "mine"}}
	if err := c.Enrich(context.Background(), e); err != nil {
		t.Fatal(err)
	}
	if e.ImageRefs["poster"] != "https://r2.theaudiodb.com/x.jpg" || e.Extra["genres"] != "House" || e.IDs["mbid"] != "rg1" || e.ImageRefs["fanart"] != "mine" {
		t.Fatalf("entity %+v", e)
	}
	// Unknown album: no change, no error.
	e = &core.Entity{Kind: core.KindMusic, IDs: map[string]string{"mbid": "zzz"}}
	if err := c.Enrich(context.Background(), e); err != nil || e.ImageRefs != nil {
		t.Fatalf("unknown %+v %v", e, err)
	}
	n := len(calls)
	if err := c.Enrich(context.Background(), &core.Entity{Kind: core.KindMusic, Title: "No artist"}); err != nil || len(calls) != n {
		t.Fatalf("skip %v %v", err, calls)
	}
	if err := client(srv.URL, "").Enrich(context.Background(), &core.Entity{IDs: map[string]string{"mbid": "rg1"}}); !errors.Is(err, metadata.ErrNotConfigured) {
		t.Fatalf("creds %v", err)
	}
}
