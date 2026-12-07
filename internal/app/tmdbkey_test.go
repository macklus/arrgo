package app

import (
	"context"
	"io"
	"log/slog"
	"testing"
)

// The user's own key wins over config.yaml, which wins over the key built into the release;
// the shared key needs a local movies/TV catalog.
func TestTMDBKeyPrecedence(t *testing.T) {
	old := DefaultTMDBKey
	DefaultTMDBKey = "builtin-key"
	defer func() { DefaultTMDBKey = old }()
	cfg := testConfig(t)
	cfg.TMDB.APIKey = ""
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a, err := New(ctx, cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), "test")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	check := func(wantKey, wantSrc string) {
		t.Helper()
		if k, src := a.tmdbKey(); k != wantKey || src != wantSrc {
			t.Fatalf("key %q from %q, want %q from %q", k, src, wantKey, wantSrc)
		}
	}
	check("", "") // no local catalog: the shared key is not used
	if err := a.SaveCatalog(ctx, "imdb", true, nil); err != nil {
		t.Fatal(err)
	}
	check("builtin-key", TMDBKeyBuiltin)
	if !a.TMDB.Configured() {
		t.Fatal("the built-in key configures TMDB")
	}
	a.Cfg.TMDB.APIKey = "config-key"
	check("config-key", TMDBKeyConfig)
	a.Repo.SetSetting(ctx, SettingTMDBKey, "my-key")
	check("my-key", TMDBKeySettings)
	a.Repo.SetSetting(ctx, SettingTMDBKey, "")
	a.Cfg.TMDB.APIKey = ""
	check("builtin-key", TMDBKeyBuiltin)
}
