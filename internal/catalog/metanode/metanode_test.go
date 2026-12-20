package metanode

import (
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/macklus/arrgo/internal/catalog"
	"github.com/macklus/arrgo/internal/catalog/metadb"
	"github.com/macklus/arrgo/internal/catalog/providers/tmdb"
	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/kit/pack"
	"github.com/macklus/arrgo/internal/store"
)

// fakeTMDB serves exports, details and changes, counting API calls.
type fakeTMDB struct {
	mu      sync.Mutex
	calls   int
	titles  map[string]string
	changed []string
}

func (f *fakeTMDB) server(t *testing.T) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		switch {
		case strings.HasPrefix(r.URL.Path, "/exports/movie_ids_"):
			var buf bytes.Buffer
			zw := gzip.NewWriter(&buf)
			fmt.Fprintln(zw, `{"adult":false,"id":438631,"original_title":"Dune","popularity":90.5}`)
			fmt.Fprintln(zw, `{"adult":false,"id":329865,"original_title":"Arrival","popularity":40}`)
			fmt.Fprintln(zw, `{"adult":false,"id":1,"original_title":"Obscure","popularity":0.1}`)
			fmt.Fprintln(zw, `{"adult":true,"id":2,"original_title":"Adult","popularity":99}`)
			zw.Close()
			w.Write(buf.Bytes())
			return
		case strings.HasPrefix(r.URL.Path, "/exports/tv_series_ids_"):
			var buf bytes.Buffer
			zw := gzip.NewWriter(&buf)
			zw.Close()
			w.Write(buf.Bytes())
			return
		}
		f.calls++
		switch {
		case strings.HasPrefix(r.URL.Path, "/movie/changes"), strings.HasPrefix(r.URL.Path, "/tv/changes"):
			var ids []string
			if strings.HasPrefix(r.URL.Path, "/movie/") {
				for _, id := range f.changed {
					ids = append(ids, `{"id":`+id+`}`)
				}
			}
			fmt.Fprintf(w, `{"results":[%s],"total_pages":1}`, strings.Join(ids, ","))
		case strings.HasPrefix(r.URL.Path, "/movie/"):
			id := strings.TrimPrefix(r.URL.Path, "/movie/")
			title, ok := f.titles[id]
			if !ok {
				w.WriteHeader(404)
				return
			}
			fmt.Fprintf(w, `{"id":%s,"title":%q,"release_date":"2021-01-01","runtime":100}`, id, title)
		case r.URL.Path == "/search/movie":
			fmt.Fprint(w, `{"results":[]}`)
		default:
			w.WriteHeader(404)
		}
	}))
}

func openMeta(t *testing.T) *metadb.DB {
	db, err := metadb.Open(context.Background(), filepath.Join(t.TempDir(), "meta-tmdb.db"), "tmdb", []core.MediaKind{core.KindMovie, core.KindTV})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func appStore(t *testing.T) store.App {
	db, err := store.OpenMigrated(context.Background(), filepath.Join(t.TempDir(), "app.db"), "app")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return store.App{DB: db}
}

// Done-when of iteration 9: an instance resolves movies without calling TMDB.
func TestMetanodePublishesAndFriendResolvesOffline(t *testing.T) {
	ctx := context.Background()
	fake := &fakeTMDB{titles: map[string]string{"438631": "Dune", "329865": "Arrival"}}
	srv := fake.server(t)
	defer srv.Close()
	key, _ := pack.LoadOrCreateKey(filepath.Join(t.TempDir(), "ed25519"))
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	node := &Node{Source: &TMDBSource{TMDB: &tmdb.Client{BaseURL: srv.URL, Key: func() string { return "k" }}, ExportURL: srv.URL + "/exports",
		MinPopularity: 1}, DB: openMeta(t), Key: key,
		Publisher: func() string { return "alice-metanode" }, Dir: filepath.Join(t.TempDir(), "meta"),
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Now: func() time.Time { return now }}
	if err := node.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if c := node.DB.Count(ctx); c[core.KindMovie] != 2 {
		t.Fatalf("seeded %v (obscure and adult titles are skipped)", c)
	}
	p, err := node.Publish(ctx)
	if err != nil || p == nil || !p.Full || p.Count != 2 {
		t.Fatalf("publish %+v %v", p, err)
	}
	feed := httptest.NewServer(http.StripPrefix("/packs/meta", Directory([]*Node{node})))
	defer feed.Close()

	// The friend: no TMDB key at all, a TMDB client that would count calls.
	friendCalls := 0
	friendTMDB := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { friendCalls++; w.WriteHeader(500) }))
	defer friendTMDB.Close()
	local := openMeta(t)
	sub := &Subscriber{DBs: map[string]*metadb.DB{"tmdb": local}, App: appStore(t), Feeds: func() []string { return []string{feed.URL + "/packs/meta/"} }}
	if n, err := sub.Sync(ctx); err != nil || n != 2 {
		t.Fatalf("subscriber: %d %v", n, err)
	}
	chain := &catalog.Chain{Providers: []core.MetadataProvider{local, &tmdb.Client{BaseURL: friendTMDB.URL, Key: func() string { return "" }}}}
	res, err := chain.Lookup(ctx, core.Query{Kind: core.KindMovie, Text: "dune", Year: 2021})
	if err != nil || len(res) != 1 || res[0].IDs["tmdb"] != "438631" {
		t.Fatalf("offline lookup: %+v %v", res, err)
	}
	e, err := chain.Get(ctx, core.KindMovie, "329865")
	if err != nil || e.Title != "Arrival" || e.Extra["runtime"] != "100" {
		t.Fatalf("offline get: %+v %v", e, err)
	}
	if friendCalls != 0 {
		t.Fatalf("the friend called TMDB %d times", friendCalls)
	}

	// A day later TMDB changes Dune's title: the node publishes a delta and the friend gets it.
	now = now.Add(24 * time.Hour)
	fake.mu.Lock()
	fake.titles["438631"], fake.changed = "Dune: Part One", []string{"438631", "999"}
	fake.mu.Unlock()
	if err := node.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	p, err = node.Publish(ctx)
	if err != nil || p == nil || p.Full || p.Count != 1 {
		t.Fatalf("delta %+v %v", p, err)
	}
	if n, err := sub.Sync(ctx); err != nil || n != 1 {
		t.Fatalf("delta sync %d %v", n, err)
	}
	if e, _ := local.Get(ctx, core.KindMovie, "438631"); e.Title != "Dune: Part One" {
		t.Fatalf("delta not applied: %+v", e)
	}
	if n, _ := sub.Sync(ctx); n != 0 {
		t.Fatalf("nothing new: %d", n)
	}
	// The node's index holds the full pack and the delta.
	if idx := node.readIndex(); len(idx.Packs) != 2 {
		t.Fatalf("index %+v", idx.Packs)
	}
}

func TestSubscriberRefusesImpostor(t *testing.T) {
	ctx := context.Background()
	app := appStore(t)
	_, real, _ := ed25519Key(t)
	app.SavePublisher(ctx, store.Publisher{PubKey: real, Name: "alice-metanode", Trust: "auto"})
	_, impostor, _ := ed25519Key(t)
	sub := &Subscriber{App: app}
	if err := sub.trust(ctx, impostor, "alice-metanode"); err == nil {
		t.Fatal("same name, other key")
	}
}

func ed25519Key(t *testing.T) (any, string, error) {
	k, err := pack.LoadOrCreateKey(filepath.Join(t.TempDir(), "k"))
	return k, pack.PublicKey(k), err
}

// A first seed interrupted half way continues: titles already stored are not fetched again.
func TestTMDBSeedResumes(t *testing.T) {
	ctx := context.Background()
	fake := &fakeTMDB{titles: map[string]string{"438631": "Dune", "329865": "Arrival"}}
	srv := fake.server(t)
	defer srv.Close()
	db := openMeta(t)
	src := &TMDBSource{TMDB: &tmdb.Client{BaseURL: srv.URL, Key: func() string { return "k" }}, ExportURL: srv.URL + "/exports", MinPopularity: 1}
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	// What the interrupted seed stored.
	if err := db.PutAt(ctx, []metadb.Record{{Kind: core.KindMovie, ID: "438631", Entity: &core.Entity{Kind: core.KindMovie, Title: "Dune",
		IDs: map[string]string{"tmdb": "438631"}}}}, now); err != nil {
		t.Fatal(err)
	}
	if err := src.Sync(ctx, db, now); err != nil {
		t.Fatal(err)
	}
	fake.mu.Lock()
	calls := fake.calls
	fake.mu.Unlock()
	if c := db.Count(ctx); c[core.KindMovie] != 2 || calls != 1 {
		t.Fatalf("count %v, %d detail calls (want 1: Arrival only)", c, calls)
	}
}
