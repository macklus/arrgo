package app

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/web"
)

// Forcing the library language for what exists renames the existing library after the
// first scan; new items are named in that language in both modes.
func TestLibraryLanguage(t *testing.T) {
	tmdbAPI := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/movie/949":
			io.WriteString(w, `{"id":949,"title":"Heat","release_date":"1995-12-15",
				"translations":{"translations":[{"iso_3166_1":"ES","iso_639_1":"es","data":{"title":"Fuego contra fuego","overview":"Atracadores."}}]}}`)
		case "/movie/949/translations":
			io.WriteString(w, `{"translations":[{"iso_3166_1":"ES","iso_639_1":"es","data":{"title":"Fuego contra fuego"}}]}`)
		default:
			io.WriteString(w, `{"results":[]}`)
		}
	}))
	defer tmdbAPI.Close()
	cfg := testConfig(t)
	cfg.TMDB.URL, cfg.TMDB.APIKey = tmdbAPI.URL, "k"
	movies := filepath.Join(cfg.DataDir, "media", "movies")
	old := filepath.Join(movies, "Heat (1995) {tmdb-949}", "Heat (1995) [Bluray-1080p].mkv")
	writeFile(t, old, 100)
	ctx := context.Background()
	a, err := New(ctx, cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), "test")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	a.Repo.SetSetting(ctx, web.SettingLanguage, "es-ES")
	a.Repo.SetSetting(ctx, web.SettingForceLanguage, "all")

	a.afterSetup(ctx) // what the setup runs when it finishes
	renamed := filepath.Join(movies, "Fuego contra fuego (1995) {tmdb-949}", "Fuego contra fuego (1995) [Bluray-1080p].mkv")
	if _, err := os.Stat(renamed); err != nil {
		t.Fatalf("existing file not renamed: %v", err)
	}
	if _, err := os.Stat(old); err == nil {
		t.Fatal("old name still there")
	}
	heat, err := a.Repo.EntityByProviderID(ctx, core.KindMovie, "tmdb", "949")
	if err != nil || heat.Title != "Heat" || heat.Extra["name_title"] != "Fuego contra fuego" || !a.Repo.HasFile(ctx, heat.ID) {
		t.Fatalf("entity %+v %v", heat, err)
	}
	// Running it again changes nothing.
	if n, _ := a.ApplyLanguage(ctx, nil); n != 0 {
		t.Fatalf("second run renamed %d files", n)
	}

	// Only for new items: existing names stay, a new movie gets its local title.
	a.Repo.SetSetting(ctx, web.SettingForceLanguage, "new")
	id, err := a.Engine.Add(ctx, core.Entity{Kind: core.KindMovie, Title: "Ronin", Year: 1998, Monitored: true,
		IDs: map[string]string{"tmdb": "8195"}, Extra: map[string]string{"local_title": "Ronin (ES)"}}, false)
	if err != nil {
		t.Fatal(err)
	}
	if e, _ := a.Repo.Entity(ctx, id); e.Path != "Ronin (ES) (1998) {tmdb-8195}" || e.Title != "Ronin" {
		t.Fatalf("new item: %+v", e)
	}
	// No language: nothing is forced.
	a.Repo.SetSetting(ctx, web.SettingLanguage, "")
	id, _ = a.Engine.Add(ctx, core.Entity{Kind: core.KindMovie, Title: "Alien", Year: 1979, Monitored: true,
		IDs: map[string]string{"tmdb": "348"}, Extra: map[string]string{"local_title": "Alien (ES)"}}, false)
	if e, _ := a.Repo.Entity(ctx, id); e.Path != "Alien (1979) {tmdb-348}" {
		t.Fatalf("without language: %q", e.Path)
	}
}
