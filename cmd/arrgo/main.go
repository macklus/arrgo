// arrgo: a single binary that replaces Sonarr, Radarr, Lidarr, Readarr, Prowlarr and Unpackerr.
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/macklus/arrgo/internal/app"
	"github.com/macklus/arrgo/internal/kit/config"
)

var version = "dev"

func main() {
	if len(os.Args) > 2 && os.Args[1] == "catalog" && os.Args[2] == "build" {
		if err := catalogBuild(os.Args[3:]); err != nil {
			slog.Error("catalog build failed", "err", err)
			os.Exit(1)
		}
		return
	}
	cfgPath := flag.String("config", envOr("ARRGO_CONFIG", "/config/config.yaml"), "path of config.yaml")
	showVersion := flag.Bool("version", false, "print the version and exit")
	flag.Parse()
	if *showVersion {
		fmt.Println(version)
		return
	}
	if flag.NArg() > 0 {
		// The usual cause: the development compose file (docker-compose.yml, `command:
		// /src/deploy/dev/arrgo-dev.sh`) used with the arrgo image, which holds no source.
		fmt.Fprintf(os.Stderr, "arrgo: unexpected argument %q.\n"+
			"This image runs arrgo by itself: remove `command:` from your compose file.\n"+
			"The repository's docker-compose.yml is the development environment and needs the source\n"+
			"tree mounted at /src; to run arrgo use deploy/docker-compose.prod.yml.\n", flag.Arg(0))
		os.Exit(2)
	}
	if err := run(*cfgPath); err != nil {
		slog.Error("arrgo failed", "err", err)
		os.Exit(1)
	}
}

func run(cfgPath string) error {
	cfg, err := config.Load(cfgPath)
	if err != nil {
		return err
	}
	log := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: parseLevel(cfg.LogLevel)}))
	slog.SetDefault(log)
	if _, err := os.Stat(cfgPath); err != nil {
		log.Warn("config file not found: using the defaults and ARRGO_* variables", "path", cfgPath)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	a, err := app.New(ctx, cfg, log, version)
	if err != nil {
		return err
	}
	defer a.Close()
	return a.Run(ctx)
}

func parseLevel(s string) slog.Level {
	var l slog.Level
	if err := l.UnmarshalText([]byte(s)); err != nil {
		return slog.LevelInfo
	}
	return l
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

// catalogBuild is `arrgo catalog build -provider <p> -out <dir>`: it indexes a provider's
// dumps and packs the database as a prebuilt catalog (used by the catalogs workflow).
func catalogBuild(args []string) error {
	fs := flag.NewFlagSet("catalog build", flag.ExitOnError)
	prov := fs.String("provider", "", "musicbrainz or openlibrary")
	out := fs.String("out", "prebuilt", "directory for the parts and manifest.json")
	cfgPath := fs.String("config", "", "optional config.yaml (dump URLs)")
	_ = fs.Parse(args)
	cfg := config.Defaults()
	if *cfgPath != "" {
		var err error
		if cfg, err = config.Load(*cfgPath); err != nil {
			return err
		}
	}
	log := slog.New(slog.NewTextHandler(os.Stdout, nil))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	m, err := app.BuildPrebuilt(ctx, cfg, log, *prov, *out, 0)
	if err != nil {
		return err
	}
	log.Info("prebuilt catalog ready", "provider", m.Provider, "items", m.Items, "size", m.Size, "parts", len(m.Parts), "dir", *out)
	return nil
}
