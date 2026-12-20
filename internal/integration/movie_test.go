//go:build integration

package integration

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/macklus/arrgo/internal/app"
	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/kit/config"
	"github.com/macklus/arrgo/internal/store"
)

// TestMovieFlow is the done-when of iteration 2 against the real qBittorrent and Jellyfin:
// a movie added in arrgo is found in a (fake) Torznab feed, downloaded by qBittorrent,
// imported into /data/media/movies and shows up in Jellyfin.
func TestMovieFlow(t *testing.T) {
	qbitURL := env(t, "ARRGO_IT_QBITTORRENT")
	jfURL := env(t, "ARRGO_IT_JELLYFIN")
	token := jellyfinToken(t, jfURL)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	title := randName("Itmovie")
	tmdbID := fmt.Sprint(900000 + time.Now().UnixNano()%99999)
	release := title + ".2019.1080p.WEB-DL.x264-ARRGO"
	payload := filepath.Join("/data/downloads/torrent", release+".mkv")
	makeVideo(t, payload)
	tor := makeTorrent(t, payload)

	mux := http.NewServeMux()
	mux.HandleFunc("/3/search/movie", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"results":[{"id":%s,"title":%q,"release_date":"2019-05-01"}]}`, tmdbID, title)
	})
	mux.HandleFunc("/3/movie/"+tmdbID, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"id":%s,"title":%q,"release_date":"2019-05-01","runtime":90,"status":"Released"}`, tmdbID, title)
	})
	var base string
	mux.HandleFunc("/torznab/api", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("t") == "caps" {
			io.WriteString(w, `<caps><searching><search available="yes"/><movie-search available="yes" supportedParams="q"/></searching></caps>`)
			return
		}
		fmt.Fprintf(w, `<rss><channel><item><title>%s</title><guid>%s</guid><link>%s/file.torrent</link>
			<enclosure url="%s/file.torrent" type="application/x-bittorrent" length="%d"/><pubDate>%s</pubDate></item></channel></rss>`,
			release, release, base, base, len(tor), time.Now().UTC().Format(time.RFC1123Z))
	})
	mux.HandleFunc("/file.torrent", func(w http.ResponseWriter, r *http.Request) { w.Write(tor) })
	srv := httptest.NewServer(mux)
	defer srv.Close()
	base = srv.URL

	cfg := config.Defaults()
	cfg.ConfigDir, cfg.DataDir = t.TempDir(), "/data"
	cfg.TMDB.URL, cfg.TMDB.APIKey = srv.URL+"/3", "k"
	cfg.Engine.TickSeconds, cfg.Engine.NotifyWindowSec = 2, 1
	a, err := app.New(ctx, cfg, slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo})), "it")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	for _, c := range []struct {
		table string
		comp  store.Component
	}{
		{store.TableSources, store.Component{Name: "fake-torznab", Type: "torznab", Enabled: true, Interval: 3600, Config: map[string]string{"url": srv.URL + "/torznab"}}},
		{store.TableClients, store.Component{Name: "qbit", Type: "qbittorrent", Enabled: true, Config: map[string]string{
			"url": qbitURL, "category": "arrgo-it", "save_path": "/data/downloads/torrent"}}},
		{store.TableMediaServers, store.Component{Name: "jellyfin", Type: "jellyfin", Enabled: true, Config: map[string]string{"url": jfURL, "token": token}}},
	} {
		if _, err := a.Repo.SaveComponent(ctx, c.table, c.comp); err != nil {
			t.Fatal(err)
		}
	}
	a.Start(ctx)

	ent, err := a.Meta.Get(ctx, core.KindMovie, tmdbID)
	if err != nil {
		t.Fatal(err)
	}
	ent.Monitored = true
	id, err := a.Engine.Add(ctx, *ent, true)
	if err != nil {
		t.Fatal(err)
	}
	folder := fmt.Sprintf("%s (2019) {tmdb-%s}", title, tmdbID)
	defer os.RemoveAll(filepath.Join("/data/media/movies", folder))
	defer os.Remove(payload)
	waitFor(t, 3*time.Minute, "the movie to be imported", func() bool { return a.Repo.HasFile(ctx, id) })
	if _, err := os.Stat(filepath.Join("/data/media/movies", folder, title+" (2019) [WEBDL-1080p].mkv")); err != nil {
		t.Fatal(err)
	}
	waitFor(t, 3*time.Minute, "jellyfin to show the movie", func() bool { return jellyfinHas(t, jfURL, token, folder) })
}
