package mediaserver

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/macklus/arrgo/internal/core"
)

func TestJellyfinNotify(t *testing.T) {
	var got map[string][]map[string]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/Library/Media/Updated" || r.Header.Get("Authorization") != `MediaBrowser Client="arrgo", Token="k"` {
			t.Errorf("unexpected request %s", r.URL.Path)
		}
		b, _ := io.ReadAll(r.Body)
		json.Unmarshal(b, &got)
		w.WriteHeader(204)
	}))
	defer srv.Close()
	j := &Jellyfin{BaseURL: srv.URL, APIKey: "k", Maps: []PathMap{{From: "/data/media", To: "/media"}}}
	if err := j.Notify(context.Background(), []string{"/data/media/movies/Dune (2021)"}); err != nil {
		t.Fatal(err)
	}
	if got["Updates"][0]["Path"] != "/media/movies/Dune (2021)" {
		t.Fatalf("path badly mapped: %v", got)
	}
}

func TestPlexNotify(t *testing.T) {
	refreshed := ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/library/sections":
			io.WriteString(w, `<MediaContainer><Directory key="1"><Location path="/media/movies"/></Directory><Directory key="2"><Location path="/media/tv"/></Directory></MediaContainer>`)
		case "/library/sections/2/refresh":
			refreshed = r.URL.Query().Get("path")
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	defer srv.Close()
	p := &Plex{BaseURL: srv.URL, Token: "t", Maps: []PathMap{{From: "/data/media", To: "/media"}}}
	if err := p.Notify(context.Background(), []string{"/data/media/tv/Show/Season 01"}); err != nil {
		t.Fatal(err)
	}
	if refreshed != "/media/tv/Show/Season 01" {
		t.Fatalf("refresh = %q", refreshed)
	}
}

type recServer struct {
	mu    sync.Mutex
	calls [][]string
}

func (r *recServer) Name() string { return "rec" }
func (r *recServer) Notify(_ context.Context, p []string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, p)
	return nil
}

func TestBatcherGroupsByFolder(t *testing.T) {
	rec := &recServer{}
	b := &Batcher{Servers: func() []core.MediaServer { return []core.MediaServer{rec} }, Window: 30 * time.Millisecond}
	b.Queue("/data/media/movies/A (2020)/A.mkv", "/data/media/movies/A (2020)/A.srt")
	b.Queue("/data/media/movies/B (2021)/B.mkv")
	time.Sleep(150 * time.Millisecond)
	rec.mu.Lock()
	defer rec.mu.Unlock()
	if len(rec.calls) != 1 || len(rec.calls[0]) != 2 {
		t.Fatalf("calls %v", rec.calls)
	}
}

func TestKodi(t *testing.T) {
	var methods []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req map[string]any
		json.NewDecoder(r.Body).Decode(&req)
		methods = append(methods, req["method"].(string))
		if p, ok := req["params"].(map[string]any); ok && p["directory"] != nil && p["directory"] != "/media/movies/X/" {
			t.Errorf("directory %v", p["directory"])
		}
		io.WriteString(w, `{"jsonrpc":"2.0","id":1,"result":"OK"}`)
	}))
	defer srv.Close()
	k := &Kodi{BaseURL: srv.URL, Maps: []PathMap{{From: "/data/media", To: "/media"}}}
	if err := k.Test(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := k.Notify(context.Background(), []string{"/data/media/movies/X"}); err != nil {
		t.Fatal(err)
	}
	if len(methods) != 2 || methods[1] != "VideoLibrary.Scan" {
		t.Fatalf("methods %v", methods)
	}
	if len(ParsePathMaps("/data/media=/media, bad")) != 1 {
		t.Fatal("ParsePathMaps")
	}
}
