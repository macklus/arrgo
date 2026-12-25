package config

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestLoadDefaultsWhenMissing(t *testing.T) {
	c, err := Load(filepath.Join(t.TempDir(), "missing.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if c.Listen != ":7890" || c.Mode != "serve" {
		t.Fatalf("unexpected defaults: %+v", c)
	}
}

func TestLoadYAMLAndEnv(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.yaml")
	os.WriteFile(p, []byte("listen: \":9000\"\nsolver:\n  url: http://a\nscan:\n  interval_min: 5\n"), 0o644)
	c, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if c.Listen != ":9000" || c.Solver.URL != "http://a" || c.Scan.IntervalMin != 5 {
		t.Fatalf("yaml not applied: %+v", c)
	}
	if err := ApplyEnv(&c, []string{"ARRGO_SOLVER_URL=http://b", "ARRGO_SCAN_WATCH=true", "ARRGO_SCAN_INTERVAL_MIN=7", "OTHER=x"}); err != nil {
		t.Fatal(err)
	}
	if c.Solver.URL != "http://b" || !c.Scan.Watch || c.Scan.IntervalMin != 7 {
		t.Fatalf("env not applied: %+v", c)
	}
	if err := ApplyEnv(&c, []string{"ARRGO_SCAN_WATCH=maybe"}); err == nil {
		t.Fatal("invalid bool should fail")
	}
}

func TestValidateMode(t *testing.T) {
	c := Defaults()
	c.Mode = "other"
	if c.Validate() == nil {
		t.Fatal("unknown mode should fail")
	}
}

func TestEnvKeys(t *testing.T) {
	keys := EnvKeys()
	for _, k := range []string{"ARRGO_LISTEN", "ARRGO_TMDB_API_KEY", "ARRGO_SCAN_WATCH"} {
		if !slices.Contains(keys, k) {
			t.Errorf("missing %s in %v", k, keys)
		}
	}
}

func TestEnsureDirs(t *testing.T) {
	c := Defaults()
	c.ConfigDir, c.DataDir = t.TempDir(), t.TempDir()
	if err := c.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(c.DataDir, "media", "movies")); err != nil {
		t.Fatal(err)
	}
}

func TestCatalogDirApart(t *testing.T) {
	c := Defaults()
	c.ConfigDir = "/config"
	if c.MetaPath("imdb") != "/config/meta/meta-imdb.db" || c.CatalogBackupDir() != "/config/backups/catalogs" {
		t.Fatalf("defaults %s %s", c.MetaPath("imdb"), c.CatalogBackupDir())
	}
	c.Catalog.Dir, c.Backup.CatalogDir = "/catalogs", "/backup/catalogs"
	if c.MetaPath("imdb") != "/catalogs/meta-imdb.db" || c.CatalogBackupDir() != "/backup/catalogs" {
		t.Fatalf("apart %s %s", c.MetaPath("imdb"), c.CatalogBackupDir())
	}
}
