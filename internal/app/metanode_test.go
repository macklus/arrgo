package app

import (
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/macklus/arrgo/internal/auth"
	"github.com/macklus/arrgo/internal/core"
)

// Done-when of iteration 9: an instance resolves movies without calling TMDB.
func TestFriendResolvesMoviesFromMetanode(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	tmdbAPI := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/exports/movie_ids_"):
			var buf bytes.Buffer
			zw := gzip.NewWriter(&buf)
			fmt.Fprintln(zw, `{"id":603,"original_title":"The Matrix","popularity":80}`)
			zw.Close()
			w.Write(buf.Bytes())
		case strings.HasPrefix(r.URL.Path, "/exports/"):
			zw := gzip.NewWriter(w)
			zw.Close()
		case r.URL.Path == "/movie/603":
			io.WriteString(w, `{"id":603,"title":"The Matrix","release_date":"1999-03-30","runtime":136,"imdb_id":"tt0133093"}`)
		default:
			io.WriteString(w, `{"results":[],"total_pages":1}`)
		}
	}))
	defer tmdbAPI.Close()

	// The metanode.
	nodeCfg := testConfig(t)
	nodeCfg.Mode, nodeCfg.TMDB.URL, nodeCfg.TMDB.APIKey = "metanode", tmdbAPI.URL, "k"
	nodeCfg.Metanode.ExportURL = tmdbAPI.URL + "/exports"
	node, err := New(ctx, nodeCfg, slog.New(slog.NewTextHandler(io.Discard, nil)), "test")
	if err != nil {
		t.Fatal(err)
	}
	defer node.Close()
	if err := node.Node.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := node.Node.Publish(ctx); err != nil {
		t.Fatal(err)
	}
	nodeSrv := httptest.NewServer(node.Web)
	defer nodeSrv.Close()

	// The friend: no TMDB key, and a TMDB that counts any call.
	var calls atomic.Int32
	friendTMDB := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1); w.WriteHeader(500) }))
	defer friendTMDB.Close()
	cfg := testConfig(t)
	cfg.TMDB.URL = friendTMDB.URL
	friend, err := New(ctx, cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), "test")
	if err != nil {
		t.Fatal(err)
	}
	defer friend.Close()
	h, _ := auth.HashPassword("admin password")
	friend.Repo.CreateUser(ctx, "admin", h, "admin")
	srv := httptest.NewServer(friend.Web)
	defer srv.Close()
	w := login(t, srv.URL, "admin", "admin password")
	if code, _, _ := w.post("/settings/packs/feeds", url.Values{"feeds": {nodeSrv.URL + "/packs/meta/"}, "sync": {"1"}}); code != http.StatusSeeOther {
		t.Fatal("feeds")
	}
	if !friend.MetadataReady() {
		t.Fatal("metadata from packs should make movies searchable")
	}
	page := w.page("/movies/add?q=matrix")
	if !strings.Contains(page, "tmdb:603") {
		t.Fatalf("lookup served from meta-tmdb.db: %s", page)
	}
	w.post("/movies/add", url.Values{"key": {"tmdb:603"}, "monitored": {"on"}})
	m, err := friend.Repo.EntityByProviderID(ctx, core.KindMovie, "imdb", "tt0133093")
	if err != nil || m.Extra["runtime"] != "136" {
		t.Fatalf("movie added from pack metadata: %+v %v", m, err)
	}
	if calls.Load() != 0 {
		t.Fatalf("the friend called TMDB %d times", calls.Load())
	}
}
