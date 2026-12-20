//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/download/qbit"
	"github.com/macklus/arrgo/internal/kit/fetch"
	"github.com/macklus/arrgo/internal/notify/mediaserver"
	"github.com/macklus/arrgo/internal/source/torznab"
)

// TestQBittorrent adds a torrent whose data is already on /data: qBittorrent checks it,
// reports it complete and arrgo finds the file at the same path.
func TestQBittorrent(t *testing.T) {
	base := env(t, "ARRGO_IT_QBITTORRENT")
	ctx := context.Background()
	name := randName("it-qbit-") + ".mkv"
	file := filepath.Join("/data/downloads/torrent", name)
	makeVideo(t, file)
	defer os.Remove(file)
	tor := makeTorrent(t, file)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(tor) }))
	defer srv.Close()

	c := &qbit.Client{URL: base, Category: "arrgo-it", SavePath: "/data/downloads/torrent"}
	waitFor(t, 2*time.Minute, "qbittorrent API", func() bool { return c.Test(ctx) == nil })
	hash, err := c.Add(ctx, core.Release{Item: core.Item{Ref: core.SourceRef("torrent+" + srv.URL + "/x.torrent")}})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Remove(ctx, hash, false)
	var p core.Progress
	waitFor(t, 2*time.Minute, "torrent complete", func() bool {
		p, err = c.Status(ctx, hash)
		return err == nil && p.Done
	})
	if p.Path != file {
		t.Fatalf("content path %q, want %q", p.Path, file)
	}
}

// TestJellyfinNotify tells Jellyfin about a new movie folder and waits until it shows up.
func TestJellyfinNotify(t *testing.T) {
	base := env(t, "ARRGO_IT_JELLYFIN")
	token := jellyfinToken(t, base)
	dir := "/data/media/movies/" + randName("It Movie ") + " (2001)"
	makeVideo(t, filepath.Join(dir, filepath.Base(dir)+".mkv"))
	defer os.RemoveAll(dir)
	j := &mediaserver.Jellyfin{BaseURL: base, APIKey: token}
	if err := j.Test(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := j.Notify(context.Background(), []string{dir}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, 2*time.Minute, "jellyfin to index the movie", func() bool { return jellyfinHas(t, base, token, filepath.Base(dir)) })
}

// TestJackettTorznab reads Jackett's API key and checks its aggregate Torznab endpoint.
func TestJackettTorznab(t *testing.T) {
	base := env(t, "ARRGO_IT_JACKETT")
	jar, _ := cookiejar.New(nil)
	hc := &http.Client{Jar: jar, Timeout: 30 * time.Second}
	var cfg struct {
		APIKey string `json:"api_key"`
	}
	waitFor(t, 2*time.Minute, "jackett", func() bool {
		resp, err := hc.Get(base + "/UI/Dashboard")
		if err != nil {
			return false
		}
		resp.Body.Close()
		resp, err = hc.Get(base + "/api/v2.0/server/config")
		if err != nil {
			return false
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return json.Unmarshal(b, &cfg) == nil && cfg.APIKey != ""
	})
	src := &torznab.Source{URL: base + "/api/v2.0/indexers/all/results/torznab/", APIKey: cfg.APIKey}
	if err := src.Test(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// TestTrawlSolver fetches a page through trawl's FlareSolverr-compatible API.
func TestTrawlSolver(t *testing.T) {
	base := env(t, "ARRGO_IT_TRAWL")
	target := env(t, "ARRGO_IT_JELLYFIN") + "/System/Info/Public"
	s := &fetch.Solver{URL: base}
	var resp *http.Response
	var err error
	waitFor(t, 3*time.Minute, "trawl", func() bool {
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		resp, err = s.Get(ctx, target)
		if err != nil {
			t.Logf("trawl: %v", err)
		}
		return err == nil
	})
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("status %d", resp.StatusCode)
	}
}
