package app

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeServices runs fake TMDB, Torznab, qBittorrent and Jellyfin servers. The fake
// qBittorrent "downloads" a torrent instantly by writing a file into dataDir.
type fakeServices struct {
	tmdb, torznab, qbit, jellyfin *httptest.Server
	mu                            sync.Mutex
	added                         []string
	notified                      []string
	feed                          string
}

func newFakes(t *testing.T, dataDir string) *fakeServices {
	f := &fakeServices{feed: `<rss><channel>
<item><title>Arrival.2016.1080p.WEB-DL.x264-GRP</title><guid>arrival-1080</guid><pubDate>` + time.Now().UTC().Format(time.RFC1123Z) + `</pubDate>
<torznab:attr name="magneturl" value="magnet:?xt=urn:btih:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa&amp;dn=Arrival.2016.1080p.WEB-DL.x264-GRP"/>
<torznab:attr name="seeders" value="10"/><size>2000000000</size></item>
<item><title>Arrival.2016.CAM-BAD</title><guid>arrival-cam</guid><torznab:attr name="magneturl" value="magnet:?xt=urn:btih:bbbb"/></item>
</channel></rss>`}
	f.tmdb = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/search/movie":
			io.WriteString(w, `{"results":[{"id":329865,"title":"Arrival","release_date":"2016-11-10"}]}`)
		case "/movie/329865":
			io.WriteString(w, `{"id":329865,"title":"Arrival","release_date":"2016-11-10","runtime":116,"imdb_id":"tt2543164","status":"Released"}`)
		default:
			w.WriteHeader(404)
		}
	}))
	f.torznab = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("t") == "caps" {
			io.WriteString(w, `<caps><searching><search available="yes"/><movie-search available="yes" supportedParams="q,imdbid"/></searching></caps>`)
			return
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		io.WriteString(w, f.feed)
	}))
	f.qbit = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		switch r.URL.Path {
		case "/api/v2/auth/login":
			http.SetCookie(w, &http.Cookie{Name: "SID", Value: "x", Path: "/"})
			io.WriteString(w, "Ok.")
		case "/api/v2/app/webapiVersion":
			io.WriteString(w, "2.11")
		case "/api/v2/torrents/createCategory":
		case "/api/v2/torrents/add":
			r.ParseMultipartForm(1 << 20)
			magnet := r.MultipartForm.Value["urls"][0]
			u, _ := url.Parse(magnet)
			name := u.Query().Get("dn")
			dir := filepath.Join(dataDir, "downloads", "torrent", name)
			os.MkdirAll(dir, 0o755)
			os.WriteFile(filepath.Join(dir, name+".mkv"), []byte("movie bytes"), 0o644)
			f.added = append(f.added, name)
			io.WriteString(w, "Ok.")
		case "/api/v2/torrents/info":
			name := ""
			if len(f.added) > 0 {
				name = f.added[len(f.added)-1]
			}
			json.NewEncoder(w).Encode([]map[string]any{{"hash": r.URL.Query().Get("hashes"), "name": name, "state": "stalledUP",
				"progress": 1, "amount_left": 0, "content_path": "/downloads/" + name}})
		default:
			w.WriteHeader(404)
		}
	}))
	f.jellyfin = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != `MediaBrowser Client="arrgo", Token="jf-key"` {
			w.WriteHeader(401)
			return
		}
		if r.URL.Path == "/Library/Media/Updated" {
			var body struct {
				Updates []struct{ Path string }
			}
			json.NewDecoder(r.Body).Decode(&body)
			f.mu.Lock()
			for _, u := range body.Updates {
				f.notified = append(f.notified, u.Path)
			}
			f.mu.Unlock()
		}
		w.WriteHeader(204)
	}))
	t.Cleanup(func() { f.tmdb.Close(); f.torznab.Close(); f.qbit.Close(); f.jellyfin.Close() })
	return f
}

type webClient struct {
	t    *testing.T
	base string
	c    *http.Client
}

var csrfRe = regexp.MustCompile(`name="_csrf" value="([^"]+)"`)

func (w *webClient) csrf(path string) string {
	w.t.Helper()
	resp, err := w.c.Get(w.base + path)
	if err != nil {
		w.t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	m := csrfRe.FindSubmatch(b)
	if m == nil {
		w.t.Fatalf("no csrf in %s (%d)", path, resp.StatusCode)
	}
	return string(m[1])
}

// setup runs the first-start wizard: login required (admin / "admin password"), library
// folders skipped.
func (w *webClient) setup() {
	w.t.Helper()
	tok := w.csrf("/setup")
	for _, step := range []struct {
		path string
		form url.Values
	}{
		{"/setup", url.Values{"require_login": {"on"}, "username": {"admin"}, "password": {"admin password"}, "confirm": {"admin password"}}},
		{"/setup/language", url.Values{"language": {""}, "force_language": {"new"}}},
		{"/setup/github", url.Values{"skip": {"1"}}},
		{"/setup/catalogs", url.Values{"skip": {"1"}}},
		{"/setup/library", url.Values{"skip": {"1"}}},
	} {
		step.form.Set("_csrf", tok)
		resp, err := w.c.PostForm(w.base+step.path, step.form)
		if err != nil {
			w.t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusSeeOther {
			w.t.Fatalf("setup %s: %d", step.path, resp.StatusCode)
		}
	}
}

func (w *webClient) post(path string, form url.Values) (int, string, string) {
	w.t.Helper()
	form.Set("_csrf", w.csrf("/account"))
	resp, err := w.c.PostForm(w.base+path, form)
	if err != nil {
		w.t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	return resp.StatusCode, resp.Header.Get("Location"), string(b)
}

// get fetches a page without following redirects: status, Location and body.
func (w *webClient) get(path string) (int, string, string) {
	w.t.Helper()
	resp, err := w.c.Get(w.base + path)
	if err != nil {
		w.t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	return resp.StatusCode, resp.Header.Get("Location"), string(b)
}

// Done-when of iteration 2 with fakes: add a movie on the web and it shows up in
// Jellyfin without touching anything else.
func TestMovieEndToEnd(t *testing.T) {
	cfg := testConfig(t)
	fakes := newFakes(t, cfg.DataDir)
	cfg.TMDB.URL = fakes.tmdb.URL
	cfg.TMDB.APIKey = "k"
	cfg.Engine.TickSeconds = 1
	cfg.Engine.NotifyWindowSec = 0
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a, err := New(ctx, cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), "test")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	a.Start(ctx)
	srv := httptest.NewServer(a.Web)
	defer srv.Close()
	jar, _ := cookiejar.New(nil)
	w := &webClient{t: t, base: srv.URL, c: &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}

	w.setup()

	check := func(code int, loc, body string) {
		t.Helper()
		if code != http.StatusSeeOther {
			t.Fatalf("expected a redirect, got %d: %s", code, body)
		}
	}
	check(w.post("/settings/sources", url.Values{"type": {"torznab"}, "name": {"jackett"}, "enabled": {"on"}, "interval": {"3600"},
		"cfg_url": {fakes.torznab.URL}, "cfg_api_key": {"x"}, "cfg_categories": {"2000"}}))
	check(w.post("/settings/clients", url.Values{"type": {"qbittorrent"}, "name": {"qbit"}, "enabled": {"on"},
		"cfg_url": {fakes.qbit.URL}, "cfg_password": {"p"}, "cfg_category": {"arrgo"},
		"cfg_path_map": {"/downloads=" + filepath.Join(cfg.DataDir, "downloads", "torrent")}}))
	check(w.post("/settings/mediaservers", url.Values{"type": {"jellyfin"}, "name": {"jellyfin"}, "enabled": {"on"},
		"cfg_url": {fakes.jellyfin.URL}, "cfg_token": {"jf-key"}, "cfg_path_map": {cfg.DataDir + "/media=/media"}}))
	// The test button reports success for a good media server.
	if _, _, body := w.post("/settings/mediaservers", url.Values{"type": {"jellyfin"}, "name": {"x"}, "action": {"test"},
		"cfg_url": {fakes.jellyfin.URL}, "cfg_token": {"jf-key"}}); !strings.Contains(body, "Test passed") {
		t.Fatalf("media server test: %s", body)
	}

	// Lookup shows TMDB results; add with search.
	resp, _ := w.c.Get(srv.URL + "/movies/add?q=arrival")
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(b), "tmdb:329865") {
		t.Fatalf("lookup page: %s", b)
	}
	_, loc, _ := w.post("/movies/add", url.Values{"key": {"tmdb:329865"}, "monitored": {"on"}, "search": {"on"}})
	if !strings.HasPrefix(loc, "/movies/") {
		t.Fatalf("add redirected to %q", loc)
	}

	want := "/media/movies/Arrival (2016) {tmdb-329865}"
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		fakes.mu.Lock()
		done := len(fakes.notified) > 0
		fakes.mu.Unlock()
		if done {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	fakes.mu.Lock()
	defer fakes.mu.Unlock()
	if len(fakes.added) != 1 || fakes.added[0] != "Arrival.2016.1080p.WEB-DL.x264-GRP" {
		t.Fatalf("qbit added %v", fakes.added)
	}
	if len(fakes.notified) != 1 || fakes.notified[0] != want {
		t.Fatalf("jellyfin notified %v, want %s", fakes.notified, want)
	}
	file := filepath.Join(cfg.DataDir, "media", "movies", "Arrival (2016) {tmdb-329865}", "Arrival (2016) [WEBDL-1080p].mkv")
	if _, err := os.Stat(file); err != nil {
		t.Fatalf("imported file: %v", err)
	}
}
