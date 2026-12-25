package store

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/macklus/arrgo/internal/core"
)

// openTest opens a migrated database of the given set in a temporary folder.
func openTest(t *testing.T, set string) *DB {
	t.Helper()
	db, err := OpenMigrated(context.Background(), filepath.Join(t.TempDir(), set+".db"), set)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func TestMigrateAllSets(t *testing.T) {
	ctx := context.Background()
	for _, set := range []string{"app", "index", "cache", "meta"} {
		t.Run(set, func(t *testing.T) {
			db := openTest(t, set)
			files, err := MigrationFiles(set)
			if err != nil || len(files) == 0 {
				t.Fatalf("no migrations for %s: %v", set, err)
			}
			var n int
			if err := db.R.QueryRowContext(ctx, `SELECT count(*) FROM schema_migrations`).Scan(&n); err != nil {
				t.Fatal(err)
			}
			if n != len(files) {
				t.Fatalf("applied %d of %d migrations", n, len(files))
			}
			// Migrating again is a no-op.
			if err := Migrate(ctx, db.W, set); err != nil {
				t.Fatal(err)
			}
			var mode string
			db.R.QueryRowContext(ctx, `PRAGMA journal_mode`).Scan(&mode)
			if mode != "wal" {
				t.Fatalf("journal_mode = %s", mode)
			}
		})
	}
}

func TestReadPoolIsReadOnly(t *testing.T) {
	db := openTest(t, "cache")
	if _, err := db.R.Exec(`INSERT INTO http_cache(key, body, expires_at) VALUES ('k', x'00', 0)`); err == nil {
		t.Fatal("the read pool must not write")
	}
}

func TestIndexFTS(t *testing.T) {
	db := openTest(t, "index")
	ctx := context.Background()
	if _, err := db.W.ExecContext(ctx, `INSERT INTO items(source_id, guid, title, title_norm, source_ref) VALUES (1, 'g', 'Dune.2021', 'dune 2021', 'magnet:?')`); err != nil {
		t.Fatal(err)
	}
	var n int
	db.R.QueryRowContext(ctx, `SELECT count(*) FROM items_fts WHERE items_fts MATCH 'dune'`).Scan(&n)
	if n != 1 {
		t.Fatalf("fts matches = %d", n)
	}
}

func TestBackup(t *testing.T) {
	db := openTest(t, "app")
	dst := filepath.Join(t.TempDir(), "b", "app.db")
	if err := Backup(context.Background(), db.W, dst); err != nil {
		t.Fatal(err)
	}
	b, err := OpenMigrated(context.Background(), dst, "app")
	if err != nil {
		t.Fatal(err)
	}
	b.Close()
}

func TestUsersAndTokens(t *testing.T) {
	a := App{openTest(t, "app")}
	ctx := context.Background()
	id, err := a.CreateFirstAdmin(ctx, "Admin", "h")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.CreateFirstAdmin(ctx, "other", "h"); err == nil {
		t.Fatal("second first-admin must fail")
	}
	u, err := a.UserByName(ctx, "admin")
	if err != nil || u.ID != id || u.Role != "admin" {
		t.Fatalf("case-insensitive lookup failed: %+v %v", u, err)
	}
	if _, err := a.CreateToken(ctx, id, "cli", "hash1"); err != nil {
		t.Fatal(err)
	}
	if got, err := a.UserByTokenHash(ctx, "hash1"); err != nil || got.ID != id {
		t.Fatalf("token lookup: %+v %v", got, err)
	}
	a.UpdateUser(ctx, id, "admin", true)
	if _, err := a.UserByTokenHash(ctx, "hash1"); err == nil {
		t.Fatal("disabled user's token must not resolve")
	}
}

func TestIndexSearch(t *testing.T) {
	x := Index{openTest(t, "index")}
	ctx := context.Background()
	x.UpsertParsed(ctx, []core.Item{{SourceID: 1, GUID: "a", Title: "Dune.2021.1080p", Ref: "magnet:?a", Parsed: core.Parsed{Title: "Dune"}}}, 1)
	res, err := x.Search(ctx, "dune", 10)
	if err != nil || len(res) != 1 || res[0].Title != "Dune.2021.1080p" {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestLikeEscaper(t *testing.T) {
	db, err := Open(t.TempDir() + "/t.db")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, c := range []struct {
		title, search string
		want          bool
	}{
		{"100% Wolf", "100%", true},
		{"1000 Wolf", "100%", false},
		{"a_b", "a_b", true},
		{"axb", "a_b", false},
		{`C:\dir`, `:\d`, true},
	} {
		var got bool
		err := db.R.QueryRow(`SELECT ? LIKE ? ESCAPE '\'`, c.title, "%"+likeEscaper.Replace(c.search)+"%").Scan(&got)
		if err != nil || got != c.want {
			t.Errorf("%q LIKE %q = %v (%v), want %v", c.title, c.search, got, err, c.want)
		}
	}
}

func TestEpisodesAiring(t *testing.T) {
	ctx := context.Background()
	a := App{openTest(t, "app")}
	sr, err := a.SaveEntity(ctx, core.Entity{Kind: core.KindTV, Title: "Show"})
	if err != nil {
		t.Fatal(err)
	}
	for i, d := range []string{"2026-11-30", "2026-12-01", "2026-12-31", "2027-01-01", ""} {
		ep := core.Entity{Kind: core.KindTV, ParentID: sr, Title: "E", Season: 1, Episode: i + 1, Extra: map[string]string{}}
		if d != "" {
			ep.Extra["air_date"] = d
		}
		if _, err := a.SaveEntity(ctx, ep); err != nil {
			t.Fatal(err)
		}
	}
	// A movie with an air_date-like extra is not an episode.
	if _, err := a.SaveEntity(ctx, core.Entity{Kind: core.KindMovie, Title: "M", Extra: map[string]string{"air_date": "2026-12-10"}}); err != nil {
		t.Fatal(err)
	}
	eps, err := a.EpisodesAiring(ctx, "2026-12-01", "2026-12-31")
	if err != nil {
		t.Fatal(err)
	}
	if len(eps) != 2 || eps[0].Episode != 2 || eps[1].Episode != 3 || eps[0].ParentID != sr {
		t.Fatalf("episodes airing in December: %+v", eps)
	}
}
