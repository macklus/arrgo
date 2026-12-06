package mediaserver

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestJellyfinNotify(t *testing.T) {
	var got map[string][]map[string]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/Library/Media/Updated" || r.Header.Get("X-MediaBrowser-Token") != "k" {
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
