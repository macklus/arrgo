// Package store opens the SQLite databases (app, index, cache, meta-*) and applies migrations.
//
// Rules: WAL, synchronous=NORMAL, busy_timeout, a single write connection per
// database and a separate read-only pool.
package store

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	_ "modernc.org/sqlite" // pure Go "sqlite" driver
)

//go:embed migrations
var migrations embed.FS

// Driver is the database/sql driver name registered by modernc.org/sqlite.
const Driver = "sqlite"

// DB groups the write connection (1) and the read pool.
type DB struct {
	W    *sql.DB
	R    *sql.DB
	Path string
}

// temp_store(MEMORY): sorts and groupings of large queries never spill to temporary files.
const pragmas = "_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(ON)&_pragma=temp_store(MEMORY)"

// Open opens a SQLite database in file, creating its folder if needed.
func Open(file string) (*DB, error) {
	if err := os.MkdirAll(filepath.Dir(file), 0o750); err != nil {
		return nil, fmt.Errorf("create db folder: %w", err)
	}
	w, err := sql.Open(Driver, "file:"+file+"?"+pragmas)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", file, err)
	}
	w.SetMaxOpenConns(1) // a single writer
	// Force creation of the file and WAL mode before opening the read-only pool.
	if err := w.Ping(); err != nil {
		w.Close()
		return nil, fmt.Errorf("open %s: %w", file, err)
	}
	// Secrets live here (component settings, API keys): owner only, also when the file
	// existed before with wider rights.
	for _, f := range []string{file, file + "-wal", file + "-shm"} {
		_ = os.Chmod(f, 0o600)
	}
	r, err := sql.Open(Driver, "file:"+file+"?mode=ro&"+pragmas)
	if err != nil {
		w.Close()
		return nil, fmt.Errorf("open %s read-only: %w", file, err)
	}
	r.SetMaxOpenConns(8)
	return &DB{W: w, R: r, Path: file}, nil
}

// OpenMigrated opens the database and applies the migrations of the named set
// (app, index, cache, meta).
func OpenMigrated(ctx context.Context, file, set string) (*DB, error) {
	db, err := Open(file)
	if err != nil {
		return nil, err
	}
	if err := Migrate(ctx, db.W, set); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

// Close closes both connections.
func (d *DB) Close() error {
	d.R.Close()
	return d.W.Close()
}

// Tx runs fn inside a write transaction.
func (d *DB) Tx(ctx context.Context, fn func(tx *sql.Tx) error) error {
	tx, err := d.W.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback() // no-op after Commit; frees the single writer if fn panics
	if err := fn(tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	return nil
}

// Migrate applies, in order, the .sql files of migrations/<name>/ that are missing.
func Migrate(ctx context.Context, db *sql.DB, name string) error {
	if _, err := db.ExecContext(ctx,
		`CREATE TABLE IF NOT EXISTS schema_migrations (version TEXT PRIMARY KEY, applied_at INTEGER NOT NULL DEFAULT (unixepoch()))`); err != nil {
		return fmt.Errorf("create schema_migrations: %w", err)
	}
	files, err := MigrationFiles(name)
	if err != nil {
		return err
	}
	for _, f := range files {
		var n int
		if err := db.QueryRowContext(ctx, `SELECT count(*) FROM schema_migrations WHERE version = ?`, f).Scan(&n); err != nil {
			return fmt.Errorf("read schema_migrations: %w", err)
		}
		if n > 0 {
			continue
		}
		body, err := migrations.ReadFile(path.Join("migrations", name, f))
		if err != nil {
			return fmt.Errorf("read migration %s/%s: %w", name, f, err)
		}
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return fmt.Errorf("begin migration: %w", err)
		}
		if _, err := tx.ExecContext(ctx, string(body)); err != nil {
			tx.Rollback()
			return fmt.Errorf("migration %s/%s: %w", name, f, err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO schema_migrations(version) VALUES (?)`, f); err != nil {
			tx.Rollback()
			return fmt.Errorf("record migration %s/%s: %w", name, f, err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("commit migration %s/%s: %w", name, f, err)
		}
	}
	return nil
}

// MigrationFiles lists the migration files of a set in application order.
func MigrationFiles(name string) ([]string, error) {
	entries, err := fs.ReadDir(migrations, path.Join("migrations", name))
	if err != nil {
		return nil, fmt.Errorf("migrations %s: %w", name, err)
	}
	var files []string
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".sql") {
			files = append(files, e.Name())
		}
	}
	sort.Strings(files)
	return files, nil
}

// Backup copies the database while it is in use, with VACUUM INTO.
func Backup(ctx context.Context, db *sql.DB, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o750); err != nil {
		return fmt.Errorf("create backup folder: %w", err)
	}
	if _, err := db.ExecContext(ctx, `VACUUM INTO ?`, dst); err != nil {
		return fmt.Errorf("vacuum into %s: %w", dst, err)
	}
	return os.Chmod(dst, 0o600)
}
