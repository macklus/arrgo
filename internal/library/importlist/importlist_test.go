package importlist

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/store"
)

type fakeLists struct{}

func (fakeLists) List(context.Context, string) ([]core.Entity, error) {
	return []core.Entity{
		{Kind: core.KindMovie, Title: "Alien", Year: 1979, IDs: map[string]string{"tmdb": "348"}},
		{Kind: core.KindMovie, Title: "Heat", Year: 1995, IDs: map[string]string{"tmdb": "949"}},
		{Kind: core.KindTV, Title: "Dark", Year: 2017, IDs: map[string]string{"tmdb": "70523"}},
	}, nil
}
func (fakeLists) Popular(context.Context, core.MediaKind) ([]core.Entity, error) { return nil, nil }

type fakeMeta struct{}

func (fakeMeta) Get(_ context.Context, k core.MediaKind, id string) (*core.Entity, error) {
	if id == "603" {
		return &core.Entity{Kind: k, Title: "The Matrix", Year: 1999, IDs: map[string]string{"tmdb": "603"}}, nil
	}
	return nil, core.ErrNotFound
}

func TestListsRespectLibraryAndExclusions(t *testing.T) {
	ctx := context.Background()
	db, _ := store.OpenMigrated(ctx, filepath.Join(t.TempDir(), "app.db"), "app")
	defer db.Close()
	app := store.App{DB: db}
	app.SaveEntity(ctx, core.Entity{Kind: core.KindMovie, Title: "Heat", IDs: map[string]string{"tmdb": "949"}})
	app.Exclude(ctx, core.KindMovie, "tmdb:348", "Alien")
	var added []string
	r := &Runner{App: app, TMDB: fakeLists{}, Meta: fakeMeta{},
		Add: func(_ context.Context, e core.Entity, _ bool) (int64, error) {
			added = append(added, e.Title)
			return app.SaveEntity(ctx, e)
		}}
	n, err := r.SyncList(ctx, store.Component{Name: "fav", Type: "tmdb_list", Config: map[string]string{"list_id": "1"}})
	if err != nil || n != 1 || added[0] != "Dark" {
		t.Fatalf("added %v (%d, %v): Heat is in the library, Alien excluded", added, n, err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "# my list\ntmdb:603\nimdb:tt0000001\n")
	}))
	defer srv.Close()
	app.SaveComponent(ctx, store.TableImportLists, store.Component{Name: "ids", Type: "ids", Enabled: true, Interval: 3600,
		Config: map[string]string{"url": srv.URL, "kind": "movie"}})
	if n, err := r.SyncAll(ctx, false); err != nil || n != 1 {
		t.Fatalf("ids list: %d %v", n, err)
	}
	if n, _ := r.SyncAll(ctx, false); n != 0 {
		t.Fatal("the interval has not passed")
	}
}

type fakeTrakt struct{ kind core.MediaKind }

func (fakeTrakt) List(_ context.Context, user, slug string) ([]core.Entity, error) {
	if user != "sean" || slug != "favs" {
		return nil, core.ErrNotFound
	}
	return []core.Entity{
		{Kind: core.KindMovie, Title: "The Matrix", IDs: map[string]string{"tmdb": "603", "imdb": "tt0133093"}},
		{Kind: core.KindMovie, Title: "No tmdb id", IDs: map[string]string{"imdb": "tt1"}},
	}, nil
}
func (fakeTrakt) Watchlist(context.Context, string) ([]core.Entity, error) { return nil, nil }
func (f *fakeTrakt) Popular(_ context.Context, k core.MediaKind, _ int) ([]core.Entity, error) {
	f.kind = k
	return []core.Entity{{Kind: k, Title: "Dark", IDs: map[string]string{"tmdb": "70523"}}}, nil
}
func (fakeTrakt) Trending(context.Context, core.MediaKind, int) ([]core.Entity, error) {
	return nil, nil
}

// Trakt lists add entries by their tmdb id (details from TMDB); entries without one are
// skipped, and without Trakt connected the list fails clearly.
func TestTraktLists(t *testing.T) {
	ctx := context.Background()
	db, _ := store.OpenMigrated(ctx, filepath.Join(t.TempDir(), "app.db"), "app")
	defer db.Close()
	app := store.App{DB: db}
	var added []string
	r := &Runner{App: app, Meta: fakeMeta{},
		Add: func(_ context.Context, e core.Entity, _ bool) (int64, error) {
			added = append(added, e.Title)
			return app.SaveEntity(ctx, e)
		}}
	list := store.Component{Name: "t", Type: "trakt_list", Config: map[string]string{"user": "sean", "list": "favs"}}
	if _, err := r.SyncList(ctx, list); err == nil {
		t.Fatal("Trakt lists need Trakt connected")
	}
	ft := &fakeTrakt{}
	r.Trakt = ft
	if n, err := r.SyncList(ctx, list); err != nil || n != 1 || added[0] != "The Matrix" {
		t.Fatalf("trakt list: %d %v %v", n, err, added)
	}
	pop := store.Component{Name: "p", Type: "trakt_popular", Config: map[string]string{"kind": "tv", "limit": "5"}}
	if n, err := r.SyncList(ctx, pop); err != nil || n != 1 || ft.kind != core.KindTV {
		t.Fatalf("trakt popular: %d %v kind=%s", n, err, ft.kind)
	}
}
