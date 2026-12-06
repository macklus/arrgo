// arrgo: un solo binario que sustituye a Sonarr, Radarr, Lidarr, Readarr, Prowlarr y Unpackerr.
package main

import (
	"context"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	_ "modernc.org/sqlite" // driver "sqlite", sin cgo

	"github.com/jpandres/arrgo/internal/config"
	"github.com/jpandres/arrgo/internal/store"
	"github.com/jpandres/arrgo/internal/web"
)

var version = "dev"

func main() {
	cfgPath := flag.String("config", envOr("ARRGO_CONFIG", "/config/config.yaml"), "ruta del config.yaml")
	flag.Parse()
	log := slog.New(slog.NewTextHandler(os.Stdout, nil))

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		log.Error("config", "err", err)
		os.Exit(1)
	}
	if err := cfg.EnsureDirs(); err != nil {
		log.Error("dirs", "err", err)
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	dbs := map[string]*store.DB{}
	for _, name := range []string{"app", "index", "cache"} {
		db, err := store.Open(cfg.DBPath(name))
		if err != nil {
			log.Error("open db", "db", name, "err", err)
			os.Exit(1)
		}
		defer db.Close()
		if err := store.Migrate(ctx, db.W, name); err != nil {
			log.Error("migrate", "db", name, "err", err)
			os.Exit(1)
		}
		dbs[name] = db
	}

	go dailyBackup(ctx, log, dbs["app"], filepath.Join(cfg.ConfigDir, "backups"))

	// TODO iteración 2: scheduler de pollers, decisor, router de descargas, pipeline de post-proceso.
	// TODO iteración 8: si cfg.Mode == "metanode", arrancar solo la sincronización de un proveedor de metadata.

	app := dbs["app"]
	w := web.New(web.Options{App: app.W, AppR: app.R, SecureCookie: cfg.SecureCookie, Version: version})
	go (&web.SQLiteStore{W: app.W, R: app.R}).Cleanup(ctx, time.Hour)

	srv := &http.Server{Addr: cfg.Listen, Handler: w.E, ReadHeaderTimeout: 10 * time.Second}
	go func() {
		log.Info("arrgo arrancado", "listen", cfg.Listen, "mode", cfg.Mode, "version", version)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Error("http", "err", err)
			stop()
		}
	}()
	<-ctx.Done()
	shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	srv.Shutdown(shutdown)
	log.Info("arrgo parado")
}

func dailyBackup(ctx context.Context, log *slog.Logger, db *store.DB, dir string) {
	t := time.NewTicker(24 * time.Hour)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-t.C:
			dst := filepath.Join(dir, "app-"+now.Format("20060102")+".db")
			if err := store.Backup(ctx, db.W, dst); err != nil {
				log.Error("backup", "err", err)
			}
		}
	}
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}
