package app

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/kit/auth"
	"github.com/macklus/arrgo/internal/store"
)

// Done-when of iteration 10: an album and a book end to end (lookup, add, search, download,
// import with their naming).
func TestAlbumAndBookEndToEnd(t *testing.T) {
	cfg := testConfig(t)
	mb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/release-group":
			io.WriteString(w, `{"release-groups":[{"id":"rg-okc","title":"OK Computer","first-release-date":"1997-05-21","primary-type":"Album",
				"artist-credit":[{"name":"Radiohead","artist":{"id":"a1"}}]}]}`)
		case "/release-group/rg-okc":
			io.WriteString(w, `{"id":"rg-okc","title":"OK Computer","first-release-date":"1997-05-21","artist-credit":[{"name":"Radiohead","artist":{"id":"a1"}}],"releases":[]}`)
		default:
			w.WriteHeader(404)
		}
	}))
	defer mb.Close()
	ol := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/search.json":
			io.WriteString(w, `{"docs":[{"key":"/works/OL893415W","title":"Dune","author_name":["Frank Herbert"],"first_publish_year":1965}]}`)
		case "/works/OL893415W.json":
			io.WriteString(w, `{"key":"/works/OL893415W","title":"Dune","authors":[{"author":{"key":"/authors/OL79034A"}}]}`)
		case "/authors/OL79034A.json":
			io.WriteString(w, `{"name":"Frank Herbert"}`)
		default:
			w.WriteHeader(404)
		}
	}))
	defer ol.Close()
	now := time.Now().UTC().Format(time.RFC1123Z)
	feed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("t") == "caps" {
			io.WriteString(w, `<caps><searching><search available="yes"/></searching></caps>`)
			return
		}
		fmt.Fprintf(w, `<rss><channel>
<item><title>Radiohead - OK Computer (1997) [FLAC]</title><guid>okc</guid><pubDate>%s</pubDate>
<torznab:attr name="magneturl" value="magnet:?xt=urn:btih:1111111111111111111111111111111111111111&amp;dn=Radiohead - OK Computer (1997) [FLAC]"/><torznab:attr name="category" value="3040"/></item>
<item><title>Frank Herbert - Dune (1965) [epub]</title><guid>dune</guid><pubDate>%s</pubDate>
<torznab:attr name="magneturl" value="magnet:?xt=urn:btih:2222222222222222222222222222222222222222&amp;dn=Frank Herbert - Dune (1965) [epub]"/><torznab:attr name="category" value="7020"/></item>
</channel></rss>`, now, now)
	}))
	defer feed.Close()
	var mu sync.Mutex
	added := map[string]string{} // hash → name
	qbit := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.URL.Path {
		case "/api/v2/torrents/add":
			r.ParseMultipartForm(1 << 20)
			u, _ := url.Parse(r.MultipartForm.Value["urls"][0])
			name := u.Query().Get("dn")
			dir := filepath.Join(cfg.DataDir, "downloads", "torrent", name)
			os.MkdirAll(dir, 0o755)
			if strings.Contains(name, "FLAC") {
				for _, tr := range []string{"01 - Airbag.flac", "02 - Paranoid Android.flac", "folder.jpg"} {
					os.WriteFile(filepath.Join(dir, tr), []byte(tr), 0o644)
				}
			} else {
				os.WriteFile(filepath.Join(dir, "Dune.epub"), []byte("epub"), 0o644)
				os.WriteFile(filepath.Join(dir, "Dune.pdf"), []byte("pdf"), 0o644)
			}
			added[strings.ToLower(strings.TrimPrefix(u.Query().Get("xt"), "urn:btih:"))] = name
		case "/api/v2/torrents/info":
			h := r.URL.Query().Get("hashes")
			json.NewEncoder(w).Encode([]map[string]any{{"hash": h, "name": added[h], "state": "uploading", "progress": 1,
				"content_path": filepath.Join(cfg.DataDir, "downloads", "torrent", added[h])}})
		}
	}))
	defer qbit.Close()

	cfg.MusicBrainz.URL, cfg.OpenLibrary.URL = mb.URL, ol.URL
	cfg.Engine.TickSeconds = 1
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a, err := New(ctx, cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), "test")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	a.Repo.SaveComponent(ctx, store.TableSources, store.Component{Name: "idx", Type: "torznab", Enabled: true, Interval: 3600, Config: map[string]string{"url": feed.URL}})
	a.Repo.SaveComponent(ctx, store.TableClients, store.Component{Name: "qbit", Type: "qbittorrent", Enabled: true, Config: map[string]string{"url": qbit.URL}})
	h, _ := auth.HashPassword("admin password")
	a.Repo.CreateUser(ctx, "admin", h, "admin")
	a.Start(ctx)
	srv := httptest.NewServer(a.Web)
	defer srv.Close()
	w := login(t, srv.URL, "admin", "admin password")

	if p := w.page("/music/add?q=" + url.QueryEscape("Radiohead - OK Computer")); !strings.Contains(p, "mbid:rg-okc") {
		t.Fatalf("music lookup: %s", p)
	}
	w.post("/music/add", url.Values{"key": {"mbid:rg-okc"}, "monitored": {"on"}, "search": {"on"}})
	if p := w.page("/books/add?q=dune"); !strings.Contains(p, "olid:OL893415W") {
		t.Fatalf("book lookup: %s", p)
	}
	w.post("/books/add", url.Values{"key": {"olid:OL893415W"}, "monitored": {"on"}, "search": {"on"}})

	albumDir := filepath.Join(cfg.DataDir, "media", "music", "Radiohead", "OK Computer (1997)")
	book := filepath.Join(cfg.DataDir, "media", "books", "Frank Herbert", "Dune (1965)", "Dune.epub")
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		_, e1 := os.Stat(filepath.Join(albumDir, "02 - Paranoid Android.flac"))
		_, e2 := os.Stat(book)
		if e1 == nil && e2 == nil {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	for _, f := range []string{filepath.Join(albumDir, "01 - Airbag.flac"), filepath.Join(albumDir, "02 - Paranoid Android.flac"), book} {
		if _, err := os.Stat(f); err != nil {
			t.Errorf("missing %s", f)
		}
	}
	al, _ := a.Repo.EntityByProviderID(ctx, core.KindMusic, "mbid", "rg-okc")
	bk, _ := a.Repo.EntityByProviderID(ctx, core.KindBook, "olid", "OL893415W")
	if a.Repo.BestQuality(ctx, al.ID) != "FLAC" || a.Repo.BestQuality(ctx, bk.ID) != "epub" {
		t.Fatalf("qualities %q %q", a.Repo.BestQuality(ctx, al.ID), a.Repo.BestQuality(ctx, bk.ID))
	}
	if files, _ := a.Repo.FilesForEntity(ctx, al.ID); len(files) != 2 {
		t.Fatalf("album files %d", len(files))
	}
	if p := w.page("/music"); !strings.Contains(p, "Radiohead - OK Computer (1997)") || !strings.Contains(p, "Downloaded") {
		t.Fatalf("music page: %s", p)
	}
}
