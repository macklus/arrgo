// Package store abre las bases SQLite (app, index, cache, meta-*) y aplica migraciones.
//
// Reglas: WAL, synchronous=NORMAL, busy_timeout, una sola conexión de escritura
// por DB y un pool de solo lectura aparte.
package store

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"io/fs"
	"path"
	"sort"
	"strings"
)

//go:embed migrations
var migrations embed.FS

// Driver es el nombre del driver database/sql. modernc.org/sqlite se registra como "sqlite"
// (se importa en cmd/arrgo para que este paquete no dependa de cgo ni del driver).
var Driver = "sqlite"

// DB agrupa la conexión de escritura (1) y la de lectura (pool).
type DB struct {
	W *sql.DB
	R *sql.DB
}

const pragmas = "_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(ON)"

// Open abre una DB SQLite en file.
func Open(file string) (*DB, error) {
	w, err := sql.Open(Driver, "file:"+file+"?"+pragmas)
	if err != nil {
		return nil, err
	}
	w.SetMaxOpenConns(1) // un solo escritor
	r, err := sql.Open(Driver, "file:"+file+"?mode=ro&"+pragmas)
	if err != nil {
		w.Close()
		return nil, err
	}
	r.SetMaxOpenConns(8)
	return &DB{W: w, R: r}, nil
}

// Close cierra ambas conexiones.
func (d *DB) Close() error {
	d.R.Close()
	return d.W.Close()
}

// Migrate aplica en orden los .sql de migrations/<name>/ que falten.
func Migrate(ctx context.Context, db *sql.DB, name string) error {
	if _, err := db.ExecContext(ctx,
		`CREATE TABLE IF NOT EXISTS schema_migrations (version TEXT PRIMARY KEY, applied_at INTEGER NOT NULL DEFAULT (unixepoch()))`); err != nil {
		return err
	}
	dir := path.Join("migrations", name)
	entries, err := fs.ReadDir(migrations, dir)
	if err != nil {
		return fmt.Errorf("migraciones %s: %w", name, err)
	}
	files := []string{}
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".sql") {
			files = append(files, e.Name())
		}
	}
	sort.Strings(files)
	for _, f := range files {
		var n int
		if err := db.QueryRowContext(ctx, `SELECT count(*) FROM schema_migrations WHERE version = ?`, f).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			continue
		}
		body, err := migrations.ReadFile(path.Join(dir, f))
		if err != nil {
			return err
		}
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, string(body)); err != nil {
			tx.Rollback()
			return fmt.Errorf("%s/%s: %w", name, f, err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO schema_migrations(version) VALUES (?)`, f); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

// Backup copia la DB en caliente a dst con VACUUM INTO.
func Backup(ctx context.Context, db *sql.DB, dst string) error {
	_, err := db.ExecContext(ctx, `VACUUM INTO ?`, dst)
	return err
}
