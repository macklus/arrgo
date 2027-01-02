// arrgo: a single binary that replaces Sonarr, Radarr, Lidarr, Readarr, Prowlarr and Unpackerr.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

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
	if len(os.Args) > 2 && os.Args[1] == "catalog" && os.Args[2] == "worker" {
		if err := catalogWorker(os.Args[3:]); err != nil {
			slog.Error("catalog worker failed", "err", err)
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

// catalogWorker is `arrgo catalog worker -provider <catalog> -work <dir>`, run every day by
// the workflow of the private catalogs repository (see docs/catalog-worker.md). The
// repository and its token come from GITHUB_REPOSITORY and GITHUB_TOKEN (ARRGO_GITHUB_REPO
// and ARRGO_GITHUB_TOKEN first), the TMDB key from ARRGO_TMDB_API_KEY.
func catalogWorker(args []string) error {
	fs := flag.NewFlagSet("catalog worker", flag.ExitOnError)
	prov := fs.String("provider", "", "catalog: "+strings.Join(app.WorkerProviders(), ", "))
	work := fs.String("work", "work", "scratch folder (tens of GB free)")
	cfgPath := fs.String("config", "", "optional config.yaml (dataset URLs)")
	lang := fs.String("language", envOr("ARRGO_LANGUAGE", "-"), `library language, e.g. es-ES ("-" = the one of the full backup, "" = none)`)
	minVotes := fs.Int("min-votes", -1, "IMDb: titles with fewer votes are left out (-1 = as the full backup)")
	minPop := fs.Float64("min-popularity", -1, "TMDB: titles below this popularity are left out (-1 = as the full backup)")
	fullDays := fs.Int("full-every-days", 7, "publish a new full backup when the current one is this many days old")
	_ = fs.Parse(args)
	cfg := config.Defaults()
	if *cfgPath != "" {
		var err error
		if cfg, err = config.Load(*cfgPath); err != nil {
			return err
		}
	}
	o := app.WorkerOptions{Provider: strings.ToLower(*prov), Work: *work,
		Repo:  envOr("ARRGO_GITHUB_REPO", os.Getenv("GITHUB_REPOSITORY")),
		Token: envOr("ARRGO_GITHUB_TOKEN", os.Getenv("GITHUB_TOKEN")),
		API:   os.Getenv("GITHUB_API_URL"), TMDBKey: os.Getenv("ARRGO_TMDB_API_KEY"),
		MinVotes: *minVotes, MinPopularity: *minPop, FullEvery: time.Duration(*fullDays) * 24 * time.Hour}
	if *lang != "-" {
		o.Language = lang
	}
	log := slog.New(slog.NewTextHandler(os.Stdout, nil))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	err := app.RunCatalogWorker(ctx, cfg, log, o)
	if errors.Is(err, app.ErrNoFullBackup) {
		// Nothing to start from yet: a warning in the workflow's summary, not a failed run.
		fmt.Println("::warning title=arrgo catalog worker::" + err.Error())
		return nil
	}
	return err
}
