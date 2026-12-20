package app

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/macklus/arrgo/internal/kit/config"
	"github.com/macklus/arrgo/internal/store"
)

func testConfig(t *testing.T) config.Config {
	c := config.Defaults()
	c.ConfigDir, c.DataDir = t.TempDir(), t.TempDir()
	c.Catalog.PrebuiltURL = ""         // tests never reach GitHub
	c.Catalog.LiveProviders = false    // nor TVmaze, AniList...
	c.Index.Identify.LivePerMinute = 0 // nor MusicBrainz or Open Library to identify releases
	return c
}

func TestNewSeedsDefaults(t *testing.T) {
	ctx := context.Background()
	a, err := New(ctx, testConfig(t), slog.New(slog.NewTextHandler(io.Discard, nil)), "test")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	repo := store.App{DB: a.AppDB}
	ps, _ := repo.Profiles(ctx)
	rs, _ := repo.RootFolders(ctx, "")
	if len(ps) != len(DefaultProfiles()) || len(rs) != 5 {
		t.Fatalf("seeded %d profiles and %d roots", len(ps), len(rs))
	}
	for _, r := range rs {
		if r.ProfileID == 0 {
			t.Errorf("root %s has no profile", r.Path)
		}
	}
	// Seeding again does not duplicate.
	if err := Seed(ctx, repo, a.Cfg); err != nil {
		t.Fatal(err)
	}
	if ps2, _ := repo.Profiles(ctx); len(ps2) != len(ps) {
		t.Fatal("seed is not idempotent")
	}
}

func TestSeedFromConfig(t *testing.T) {
	ctx := context.Background()
	cfg := testConfig(t)
	cfg.Profiles = DefaultProfiles()[:1]
	cfg.Profiles[0].Name = "Mine"
	cfg.RootFolders = []config.RootFolder{{Kind: "movie", Path: filepath.Join(cfg.DataDir, "films"), Profile: "Mine"}}
	a, err := New(ctx, cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), "test")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	repo := store.App{DB: a.AppDB}
	rs, _ := repo.RootFolders(ctx, "")
	ps, _ := repo.Profiles(ctx)
	// The config's profile, plus the games profile every install gets.
	mine := map[string]int64{}
	for _, p := range ps {
		mine[p.Kind] = p.ID
	}
	if len(ps) != 2 || mine["game"] == 0 || len(rs) != 1 || rs[0].ProfileID != mine["movie"] {
		t.Fatalf("config seed: %+v %+v", ps, rs)
	}
}

func TestBackupNowPrunes(t *testing.T) {
	ctx := context.Background()
	cfg := testConfig(t)
	cfg.Backup.Keep = 2
	a, err := New(ctx, cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), "test")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	dir := filepath.Join(cfg.ConfigDir, "backups")
	for _, n := range []string{"app-20000101-000000.db", "app-20000102-000000.db"} {
		os.WriteFile(filepath.Join(dir, n), nil, 0o600)
	}
	if _, err := a.BackupNow(ctx); err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 2 || entries[0].Name() != "app-20000102-000000.db" {
		t.Fatalf("backups left: %v", entries)
	}
}

func entityFilterTitle(s string) store.EntityFilter {
	return store.EntityFilter{Search: s, ParentID: -1}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }
