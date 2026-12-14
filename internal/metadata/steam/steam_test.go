package steam

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/metadata"
)

const searchJSON = `{"desc":"","items":[
{"name":"Portal 2","logo":"https:\/\/cdn.example\/store_item_assets\/steam\/apps\/620\/abc\/capsule_sm_120.jpg?t=1"},
{"name":"Portal &amp; Friends","logo":"https:\/\/cdn.example\/store_item_assets\/steam\/apps\/700\/capsule_sm_120.jpg?t=2"},
{"name":"Portal Bundle","logo":"https:\/\/cdn.example\/store_item_assets\/steam\/bundles\/55\/capsule_sm_120.jpg"}]}`

const portal2JSON = `{"620":{"success":true,"data":{"type":"game","name":"Portal 2","steam_appid":620,
"short_description":"The &quot;Perpetual Testing Initiative&quot; <b>expanded</b>.",
"header_image":"https://cdn.example/620/header.jpg",
"background_raw":"https://store.example/bg/620",
"release_date":{"coming_soon":false,"date":"18 Apr, 2011"},
"platforms":{"windows":true,"mac":false,"linux":true},
"genres":[{"id":"1","description":"Action"},{"id":"25","description":"Adventure"}],
"developers":["Valve"],"publishers":["Valve","Electronic Arts"]}}}`

const friendsJSON = `{"700":{"success":true,"data":{"type":"game","name":"Portal & Friends","steam_appid":700,
"header_image":"https://cdn.example/700/header.jpg","release_date":{"coming_soon":false,"date":"Mar 12, 2020"},
"platforms":{"windows":true,"mac":true,"linux":false}}}}`

const soundtrackJSON = `{"800":{"success":true,"data":{"type":"music","name":"Portal 2 Soundtrack","steam_appid":800,
"release_date":{"coming_soon":false,"date":"2011"},"platforms":{"windows":true}}}}`

func server(t *testing.T) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch r.URL.Path {
		case "/search/results/":
			if q.Get("term") != "portal" || q.Get("category1") != "998" || q.Get("json") != "1" {
				t.Errorf("search query %q", r.URL.RawQuery)
			}
			io.WriteString(w, searchJSON)
		case "/api/appdetails":
			switch q.Get("appids") {
			case "620":
				io.WriteString(w, portal2JSON)
			case "700":
				io.WriteString(w, friendsJSON)
			case "800":
				io.WriteString(w, soundtrackJSON)
			default:
				io.WriteString(w, `{"`+q.Get("appids")+`":{"success":false}}`)
			}
		case "/store_item_assets/steam/apps/620/library_600x900.jpg":
			if r.Method != http.MethodHead {
				t.Errorf("artwork probe method %s", r.Method)
			}
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
}

func client(url string) *Client {
	c := New(url, nil, nil)
	c.CDNURL = url
	c.G = &metadata.JSONGetter{Name: Info.Name} // no rate limit in tests
	return c
}

func TestLookup(t *testing.T) {
	srv := server(t)
	defer srv.Close()
	res, err := client(srv.URL).Lookup(context.Background(), core.Query{Kind: core.KindGame, Text: "portal"})
	if err != nil {
		t.Fatal(err)
	}
	if len(res) != 2 {
		t.Fatalf("results %+v", res)
	}
	e := res[0]
	if e.Title != "Portal 2" || e.Kind != core.KindGame || e.IDs["steam"] != "620" || e.Extra["platform"] != "pc" {
		t.Errorf("entity %+v", e)
	}
	if e.ImageRefs["poster"] != "https://cdn.example/store_item_assets/steam/apps/620/abc/capsule_231x87.jpg?t=1" {
		t.Errorf("poster %q", e.ImageRefs["poster"])
	}
	if res[1].Title != "Portal & Friends" || res[1].IDs["steam"] != "700" {
		t.Errorf("second %+v", res[1])
	}
	if _, ok := e.Extra["tags"]; ok {
		t.Error("tags must not be set")
	}
}

func TestLookupFilters(t *testing.T) {
	srv := server(t)
	defer srv.Close()
	c := client(srv.URL)
	ctx := context.Background()
	for _, q := range []core.Query{
		{Kind: core.KindGame, Text: "portal", Platform: "ps2"},
		{Kind: core.KindMovie, Text: "portal"},
		{Kind: core.KindGame, Text: ""},
	} {
		res, err := c.Lookup(ctx, q)
		if err != nil || len(res) != 0 {
			t.Errorf("%+v: %v %+v", q, err, res)
		}
	}
	for _, p := range []string{"pc", "mac", "linux"} {
		if res, _ := c.Lookup(ctx, core.Query{Kind: core.KindGame, Text: "portal", Platform: p}); len(res) != 2 {
			t.Errorf("platform %s: %d results", p, len(res))
		}
	}
	// Year filter: Portal 2 (2011) stays with 2012 (±1), Portal & Friends (2020) goes.
	res, err := c.Lookup(ctx, core.Query{Kind: core.KindGame, Text: "portal", Year: 2012})
	if err != nil {
		t.Fatal(err)
	}
	if len(res) != 1 || res[0].IDs["steam"] != "620" || res[0].Extra["release_date"] != "2011-04-18" {
		t.Errorf("year filter %+v", res)
	}
}

func TestByYearSkipsNonGames(t *testing.T) {
	srv := server(t)
	defer srv.Close()
	in := []core.Entity{{IDs: map[string]string{"steam": "800"}}, {IDs: map[string]string{"steam": "620"}}}
	out := client(srv.URL).byYear(context.Background(), in, 2011)
	if len(out) != 1 || out[0].IDs["steam"] != "620" {
		t.Errorf("byYear %+v", out)
	}
}

func TestGet(t *testing.T) {
	srv := server(t)
	defer srv.Close()
	e, err := client(srv.URL).Get(context.Background(), core.KindGame, "620")
	if err != nil {
		t.Fatal(err)
	}
	if e.Title != "Portal 2" || e.Year != 2011 || e.IDs["steam"] != "620" {
		t.Errorf("entity %+v", e)
	}
	if e.Overview != `The "Perpetual Testing Initiative" expanded.` {
		t.Errorf("overview %q", e.Overview)
	}
	want := map[string]string{"release_date": "2011-04-18", "platform": "pc", "platforms": "pc,linux",
		"genres": "Action, Adventure", "developer": "Valve", "publisher": "Valve, Electronic Arts", "type": "game"}
	for k, v := range want {
		if e.Extra[k] != v {
			t.Errorf("Extra[%s] = %q, want %q", k, e.Extra[k], v)
		}
	}
	if e.ImageRefs["poster"] != srv.URL+"/store_item_assets/steam/apps/620/library_600x900.jpg" {
		t.Errorf("poster %q", e.ImageRefs["poster"])
	}
	if e.ImageRefs["fanart"] != "https://store.example/bg/620" {
		t.Errorf("fanart %q", e.ImageRefs["fanart"])
	}

	// No library capsule on the CDN: header_image is the poster; no background: no fanart.
	f, err := client(srv.URL).Get(context.Background(), "", "steam:700")
	if err != nil {
		t.Fatal(err)
	}
	if f.ImageRefs["poster"] != "https://cdn.example/700/header.jpg" || f.ImageRefs["fanart"] != "" {
		t.Errorf("images %+v", f.ImageRefs)
	}
	if f.Extra["release_date"] != "2020-03-12" || f.Year != 2020 || f.Extra["platforms"] != "pc,mac" {
		t.Errorf("extra %+v", f.Extra)
	}
}

func TestGetNotFound(t *testing.T) {
	srv := server(t)
	defer srv.Close()
	c := client(srv.URL)
	for _, id := range []string{"1", "abc"} {
		if _, err := c.Get(context.Background(), core.KindGame, id); !errors.Is(err, core.ErrNotFound) {
			t.Errorf("%s: err %v", id, err)
		}
	}
}

type memCache map[string][]byte

func (m memCache) Get(_ context.Context, k string) ([]byte, bool) { b, ok := m[k]; return b, ok }
func (m memCache) Put(_ context.Context, k string, b []byte, _ time.Duration) error {
	m[k] = b
	return nil
}

func TestArtworkProbeCached(t *testing.T) {
	heads := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			heads++
		}
	}))
	defer srv.Close()
	c := client(srv.URL)
	c.Cache = memCache{}
	u := c.asset("620", "library_600x900.jpg")
	if !c.exists(context.Background(), u) || !c.exists(context.Background(), u) || heads != 1 {
		t.Errorf("heads %d", heads)
	}
}

func TestParseDate(t *testing.T) {
	for in, want := range map[string]struct {
		date string
		year int
	}{
		"12 Mar, 2020": {"2020-03-12", 2020},
		"Mar 12, 2020": {"2020-03-12", 2020},
		"2020":         {"", 2020},
		"Mar 2020":     {"", 2020},
		"Q1 2025":      {"", 2025},
		"Coming soon":  {"", 0},
		"":             {"", 0},
	} {
		d, y := parseDate(in)
		if d != want.date || y != want.year {
			t.Errorf("%q: %q %d", in, d, y)
		}
	}
	if strings.Contains(Info.About, "tags") || len(Info.Fields) != 0 {
		t.Error("Info must be keyless")
	}
}
