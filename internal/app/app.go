// Package app wires every component together: databases, web server and background loops.
package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/macklus/arrgo/internal/config"
	"github.com/macklus/arrgo/internal/events"
	"github.com/macklus/arrgo/internal/store"
	"github.com/macklus/arrgo/internal/web"
)

// App is a running arrgo instance.
type App struct {
	Cfg     config.Config
	Log     *slog.Logger
	Version string

	AppDB   *store.DB
	IndexDB *store.DB
	CacheDB *store.DB

	Events *events.Hub
	Web    *web.Server
}

// New opens the databases and builds every component. Close releases them.
func New(ctx context.Context, cfg config.Config, log *slog.Logger, version string) (*App, error) {
	if err := cfg.EnsureDirs(); err != nil {
		return nil, err
	}
	a := &App{Cfg: cfg, Log: log, Version: version}
	var err error
	if a.AppDB, err = store.OpenMigrated(ctx, cfg.DBPath("app"), "app"); err != nil {
		return nil, err
	}
	if a.IndexDB, err = store.OpenMigrated(ctx, cfg.DBPath("index"), "index"); err != nil {
		a.Close()
		return nil, err
	}
	if a.CacheDB, err = store.OpenMigrated(ctx, cfg.DBPath("cache"), "cache"); err != nil {
		a.Close()
		return nil, err
	}
	repo := store.App{DB: a.AppDB}
	if err := Seed(ctx, repo, cfg); err != nil {
		a.Close()
		return nil, err
	}
	a.Events = events.New()
	a.Web = web.New(web.Options{
		App: repo, SecureCookie: cfg.SecureCookie, Version: version, Log: log, Events: a.Events,
		Limiter: web.NewLoginLimiter(cfg.Login.MaxAttempts, time.Duration(cfg.Login.WindowMin)*time.Minute),
	})
	return a, nil
}

// Close closes the databases.
func (a *App) Close() {
	for _, db := range []*store.DB{a.CacheDB, a.IndexDB, a.AppDB} {
		if db != nil {
			db.Close()
		}
	}
}

// Run starts the background loops and the HTTP server until ctx is cancelled.
func (a *App) Run(ctx context.Context) error {
	go a.dailyBackup(ctx)
	go (&web.SQLiteStore{W: a.AppDB.W, R: a.AppDB.R}).Cleanup(ctx, time.Hour)

	srv := &http.Server{Addr: a.Cfg.Listen, Handler: a.Web, ReadHeaderTimeout: 10 * time.Second}
	errc := make(chan error, 1)
	go func() {
		a.Log.Info("arrgo started", "listen", a.Cfg.Listen, "mode", a.Cfg.Mode, "version", a.Version)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errc <- err
		}
	}()
	select {
	case <-ctx.Done():
	case err := <-errc:
		return fmt.Errorf("http server: %w", err)
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdown)
	a.Log.Info("arrgo stopped")
	return nil
}

// BackupNow writes a hot copy of app.db into /config/backups and prunes old ones.
func (a *App) BackupNow(ctx context.Context) (string, error) {
	dir := filepath.Join(a.Cfg.ConfigDir, "backups")
	dst := filepath.Join(dir, "app-"+time.Now().Format("20060102-150405")+".db")
	if err := store.Backup(ctx, a.AppDB.W, dst); err != nil {
		return "", err
	}
	if err := pruneBackups(dir, a.Cfg.Backup.Keep); err != nil {
		a.Log.Warn("prune backups", "err", err)
	}
	return dst, nil
}

func (a *App) dailyBackup(ctx context.Context) {
	t := time.NewTicker(24 * time.Hour)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if dst, err := a.BackupNow(ctx); err != nil {
				a.Log.Error("backup failed", "err", err)
			} else {
				a.Log.Info("backup written", "path", dst)
			}
		}
	}
}

// pruneBackups keeps the newest `keep` app-*.db files.
func pruneBackups(dir string, keep int) error {
	if keep <= 0 {
		return nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	var names []string
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "app-") && strings.HasSuffix(e.Name(), ".db") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	for len(names) > keep {
		if err := os.Remove(filepath.Join(dir, names[0])); err != nil {
			return err
		}
		names = names[1:]
	}
	return nil
}
