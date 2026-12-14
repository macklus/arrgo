package fanart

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

func server(t *testing.T, calls *[]string) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*calls = append(*calls, r.URL.Path)
		if r.URL.Query().Get("api_key") != "k1" {
			t.Errorf("api_key %q", r.URL.Query().Get("api_key"))
		}
		switch r.URL.Path {
		case "/movies/603":
			io.WriteString(w, `{"name":"The Matrix","tmdb_id":"603","imdb_id":"tt0133093",
				"movieposter":[{"id":"1","url":"https://a/p-de.jpg","lang":"de","likes":"9"},
					{"id":"2","url":"https://a/p-en-low.jpg","lang":"en","likes":"1"},
					{"id":"3","url":"https://a/p-en.jpg","lang":"en","likes":"5"}],
				"moviebackground":[{"id":"4","url":"https://a/bg.jpg","lang":"","likes":"3"}],
				"movielogo":[{"id":"5","url":"https://a/logo-sd.png","lang":"en","likes":"2"}],
				"hdmovieclearart":[{"id":"6","url":"https://a/clear.png","lang":"00","likes":"0"}],
				"moviebanner":[{"id":"7","url":"https://a/banner.jpg","lang":"en","likes":"0"}],
				"moviethumb":[{"id":"8","url":"https://a/thumb.jpg","lang":"en","likes":"0"}]}`)
		case "/tv/81189":
			io.WriteString(w, `{"name":"Breaking Bad","thetvdb_id":"81189",
				"hdtvlogo":[{"id":"1","url":"https://a/tvlogo.png","lang":"en","likes":"4"}],
				"tvposter":[{"id":"2","url":"https://a/tvposter.jpg","lang":"en","likes":"4"}],
				"showbackground":[{"id":"3","url":"https://a/showbg.jpg","lang":"","likes":"1","season":"all"}]}`)
		case "/music/a1":
			io.WriteString(w, `{"name":"Radiohead","mbid_id":"a1",
				"artistbackground":[{"id":"1","url":"https://a/artistbg.jpg","likes":"2"}],
				"hdmusiclogo":[{"id":"2","url":"https://a/musiclogo.png","likes":"1"}],
				"albums":{"rg1":{"albumcover":[{"id":"3","url":"https://a/cover.jpg","likes":"6"}],
					"cdart":[{"id":"4","url":"https://a/cd.png","likes":"1","disc":"1","size":"1000"}]}}}`)
		case "/music/albums/rg2":
			io.WriteString(w, `{"name":"Other","mbid_id":"a2","albums":{"rg2":{"albumcover":[{"id":"5","url":"https://a/cover2.jpg","likes":"0"}]}}}`)
		default:
			w.WriteHeader(404)
			io.WriteString(w, `{"status":"error","error message":"Not found"}`)
		}
	}))
}

func client(url string) *Client {
	c := New(url, nil, func(f string) string {
		if f == "api_key" {
			return "k1"
		}
		return ""
	})
	c.G.Interval = 0
	return c
}

func TestMovieFillsOnlyMissing(t *testing.T) {
	var calls []string
	srv := server(t, &calls)
	defer srv.Close()
	e := &core.Entity{Kind: core.KindMovie, IDs: map[string]string{"tmdb": "603", "imdb": "tt0133093"},
		ImageRefs: map[string]string{"poster": "https://tmdb/poster.jpg"}}
	if err := client(srv.URL).Enrich(context.Background(), e); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"poster": "https://tmdb/poster.jpg", "fanart": "https://a/bg.jpg", "logo": "https://a/logo-sd.png",
		"clearart": "https://a/clear.png", "banner": "https://a/banner.jpg", "thumb": "https://a/thumb.jpg",
	}
	for k, v := range want {
		if e.ImageRefs[k] != v {
			t.Errorf("%s = %q, want %q", k, e.ImageRefs[k], v)
		}
	}
}

func TestBestPrefersEnglishThenLikes(t *testing.T) {
	im := images{"movieposter": {
		{URL: "de", Lang: "de", Likes: "9"}, {URL: "en1", Lang: "en", Likes: "1"}, {URL: "en5", Lang: "en", Likes: "5"},
	}}
	if got := im.best("movieposter"); got != "en5" {
		t.Fatalf("best %q", got)
	}
	if got := (images{"x": {{URL: "fr", Lang: "fr", Likes: "1"}}}).best("x"); got != "fr" {
		t.Fatalf("fallback %q", got)
	}
}

func TestTVByTVDBAndSkipWithoutID(t *testing.T) {
	var calls []string
	srv := server(t, &calls)
	defer srv.Close()
	c := client(srv.URL)
	e := &core.Entity{Kind: core.KindTV, IDs: map[string]string{"tvdb": "81189"}}
	if err := c.Enrich(context.Background(), e); err != nil {
		t.Fatal(err)
	}
	if e.ImageRefs["poster"] != "https://a/tvposter.jpg" || e.ImageRefs["logo"] != "https://a/tvlogo.png" || e.ImageRefs["fanart"] != "https://a/showbg.jpg" {
		t.Fatalf("tv images %v", e.ImageRefs)
	}
	calls = nil
	noID := &core.Entity{Kind: core.KindTV, IDs: map[string]string{"tmdb": "1396"}}
	if err := c.Enrich(context.Background(), noID); err != nil || len(calls) != 0 || noID.ImageRefs != nil {
		t.Fatalf("no tvdb id: err %v calls %v images %v", err, calls, noID.ImageRefs)
	}
	missing := &core.Entity{Kind: core.KindMovie, IDs: map[string]string{"tmdb": "999"}}
	if err := c.Enrich(context.Background(), missing); err != nil {
		t.Fatalf("404 should be nothing to fill: %v", err)
	}
}

func TestMusic(t *testing.T) {
	var calls []string
	srv := server(t, &calls)
	defer srv.Close()
	c := client(srv.URL)
	e := &core.Entity{Kind: core.KindMusic, IDs: map[string]string{"mbid": "rg1"}, Extra: map[string]string{"artist_mbid": "a1"}}
	if err := c.Enrich(context.Background(), e); err != nil {
		t.Fatal(err)
	}
	if e.ImageRefs["poster"] != "https://a/cover.jpg" || e.ImageRefs["clearart"] != "https://a/cd.png" ||
		e.ImageRefs["fanart"] != "https://a/artistbg.jpg" || e.ImageRefs["logo"] != "https://a/musiclogo.png" {
		t.Fatalf("music images %v", e.ImageRefs)
	}
	if len(calls) != 1 {
		t.Fatalf("album found in the artist answer, calls %v", calls)
	}
	e2 := &core.Entity{Kind: core.KindMusic, IDs: map[string]string{"mbid": "rg2"}}
	if err := c.Enrich(context.Background(), e2); err != nil || e2.ImageRefs["poster"] != "https://a/cover2.jpg" {
		t.Fatalf("album only: %v %v", e2.ImageRefs, err)
	}
}

func TestNotConfigured(t *testing.T) {
	c := New("http://127.0.0.1:1", nil, func(string) string { return "" })
	err := c.Enrich(context.Background(), &core.Entity{Kind: core.KindMovie, IDs: map[string]string{"tmdb": "603"}})
	if !errors.Is(err, metadata.ErrNotConfigured) {
		t.Fatalf("err %v", err)
	}
}
