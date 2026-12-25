// Package config loads /config/config.yaml and applies ARRGO_* environment overrides.
// Default paths are meant for Docker.
package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/macklus/arrgo/internal/search/quality"
)

// PathMap translates an arrgo path prefix into the path another service sees.
type PathMap struct {
	From string `yaml:"from" json:"from"`
	To   string `yaml:"to" json:"to"`
}

// RootFolder seeds a root folder on first start.
type RootFolder struct {
	Kind    string `yaml:"kind"`
	Path    string `yaml:"path"`
	Profile string `yaml:"profile"`
}

// MediaServer seeds a media server on first start.
type MediaServer struct {
	Type    string    `yaml:"type"` // plex | jellyfin | emby | kodi
	Name    string    `yaml:"name"`
	URL     string    `yaml:"url"`
	Token   string    `yaml:"token"`
	User    string    `yaml:"user"` // kodi
	Pass    string    `yaml:"password"`
	PathMap []PathMap `yaml:"path_map"`
}

// Config is the bootstrap configuration. Everything that can be edited from the web
// (profiles, root folders, sources, clients, media servers) is only seeded from here
// on first start; after that the database is the source of truth.
type Config struct {
	Mode         string `yaml:"mode"` // serve | metanode
	Listen       string `yaml:"listen"`
	SecureCookie bool   `yaml:"secure_cookie"` // true when served over HTTPS (reverse proxy)
	BaseURL      string `yaml:"base_url"`      // public URL, used in feeds and notifications
	// AllowedHosts are host names arrgo is reached under, comma separated, besides IPs, local
	// names and base_url's host. Checked only without login (DNS rebinding).
	AllowedHosts string `yaml:"allowed_hosts"`
	// TrustedProxies are the reverse proxies (IPs or CIDRs, comma separated) whose
	// X-Forwarded-For is believed. Empty: the connection's address is the client's.
	TrustedProxies string `yaml:"trusted_proxies"`
	LogLevel       string `yaml:"log_level"` // debug | info | warn | error

	ConfigDir string `yaml:"config_dir"` // /config
	DataDir   string `yaml:"data_dir"`   // /data

	Solver struct {
		URL string `yaml:"url"` // trawl: http://trawl:8191/v1
	} `yaml:"solver"`

	TMDB struct {
		APIKey string `yaml:"api_key"` // v3 API key or v4 read access token
		URL    string `yaml:"url"`     // API base, for tests and proxies
	} `yaml:"tmdb"`

	MusicBrainz struct {
		URL string `yaml:"url"` // web service base, for tests and mirrors
	} `yaml:"musicbrainz"`

	OpenLibrary struct {
		URL string `yaml:"url"`
	} `yaml:"openlibrary"`

	Telegram struct {
		APIID   int    `yaml:"api_id"`   // from https://my.telegram.org
		APIHash string `yaml:"api_hash"` // from https://my.telegram.org
		// LiveUpdates reads a channel as soon as Telegram pushes a new message, instead of
		// with the other sources every cycle (keeps the connection open: off for NAS use).
		LiveUpdates bool `yaml:"live_updates"`
	} `yaml:"telegram"`

	Profiles     []quality.Profile `yaml:"profiles"`
	RootFolders  []RootFolder      `yaml:"root_folders"`
	MediaServers []MediaServer     `yaml:"media_servers"`

	Scan struct {
		IntervalMin int  `yaml:"interval_min"`
		Watch       bool `yaml:"watch"` // fsnotify; disable on NFS/SMB
	} `yaml:"scan"`

	Images struct {
		Mode string `yaml:"mode"` // ref (references only)
	} `yaml:"images"`

	Engine struct {
		TickSeconds        int `yaml:"tick_seconds"`         // download tracking interval
		BacklogIntervalMin int `yaml:"backlog_interval_min"` // active search for wanted items
		NotifyWindowSec    int `yaml:"notify_window_seconds"`
		StalledMin         int `yaml:"stalled_minutes"` // no progress for this long → failed
	} `yaml:"engine"`

	Index struct {
		RetentionDays int `yaml:"retention_days"` // drop unmatched items older than this
		// Identification of indexed releases and library items in the metadata providers.
		Identify struct {
			LivePerMinute int `yaml:"live_per_minute"` // live API lookups a minute for titles the catalogs do not know (0 = catalogs only)
			RetryDays     int `yaml:"retry_days"`      // titles not found are tried again after this many days
		} `yaml:"identify"`
	} `yaml:"index"`

	Recycle struct {
		Days int `yaml:"days"` // recycle bin folders older than this are deleted (0 = keep)
	} `yaml:"recycle"`

	Backup struct {
		Keep int `yaml:"keep"` // daily backups kept
		// CatalogDir holds the backups of the local catalogs (meta DBs), big files: point it
		// at another disk to survive the loss of /config ("" = /config/backups/catalogs).
		CatalogDir  string `yaml:"catalog_dir"`
		CatalogKeep int    `yaml:"catalog_keep"` // backups kept per catalog
	} `yaml:"backup"`

	Login struct {
		MaxAttempts int `yaml:"max_attempts"` // per IP and window
		WindowMin   int `yaml:"window_minutes"`
	} `yaml:"login"`

	Metanode struct {
		Providers     string `yaml:"providers"`    // comma separated: tmdb, musicbrainz, openlibrary, imdb
		IntervalMin   int    `yaml:"interval_min"` // sync and delta publication interval
		FullEveryDays int    `yaml:"full_every_days"`

		TMDB struct {
			ExportURL     string  `yaml:"export_url"`     // daily ID exports base
			MinPopularity float64 `yaml:"min_popularity"` // titles below this popularity are not mirrored
			MaxItems      int     `yaml:"max_items"`      // per kind on the first seed (0 = no limit)
		} `yaml:"tmdb"`

		MusicBrainz struct {
			DumpURL  string `yaml:"dump_url"`  // JSON dumps base
			Types    string `yaml:"types"`     // primary types kept, comma separated ("" = all)
			MaxItems int    `yaml:"max_items"` // most voted release groups kept (0 = no limit)
		} `yaml:"musicbrainz"`

		OpenLibrary struct {
			DumpURL      string `yaml:"dump_url"`      // monthly dumps base
			RequireCover bool   `yaml:"require_cover"` // skip works without a cover
			MaxItems     int    `yaml:"max_items"`     // works kept from a dump (0 = no limit)
			MaxChanges   int    `yaml:"max_changes"`   // works refreshed per sync from recent changes
		} `yaml:"openlibrary"`

		IMDb struct {
			DatasetURL  string `yaml:"dataset_url"`  // TSV datasets base
			WikidataURL string `yaml:"wikidata_url"` // SPARQL endpoint for TMDB ids ("off" = none)
			MinVotes    int    `yaml:"min_votes"`    // titles with fewer votes are not mirrored
			MaxItems    int    `yaml:"max_items"`    // per kind (0 = no limit)
		} `yaml:"imdb"`
	} `yaml:"metanode"`

	Metadata struct {
		FeedSyncMin int `yaml:"feed_sync_minutes"` // how often metadata pack feeds are checked
	} `yaml:"metadata"`

	// Catalog holds the defaults of the local catalogs (Settings → Connectors → Media
	// providers); the dump URLs are the metanode ones.
	// The defaults download everything.
	Catalog struct {
		IMDbMinVotes            int     `yaml:"imdb_min_votes"`            // titles with fewer IMDb votes are left out (0 = all, also unrated)
		TMDBMinPopularity       float64 `yaml:"tmdb_min_popularity"`       // titles below this popularity are left out (0 = all)
		MusicBrainzTypes        string  `yaml:"musicbrainz_types"`         // release group types kept, comma separated ("" = all)
		OpenLibraryRequireCover bool    `yaml:"openlibrary_require_cover"` // only works with a cover
		PrebuiltURL             string  `yaml:"prebuilt_url"`              // releases holding the prebuilt catalogs ("" = off)
		// Dir holds the local catalogs (meta-<provider>.db), apart from the app's own state:
		// they can live on a volume of their own ("" = /config/meta).
		Dir       string `yaml:"dir"`
		Autostart string `yaml:"autostart"` // catalogs enabled and indexed at start-up, comma separated (prebuilt when published)
		// LiveProviders connects the live providers that need no key from the first start,
		// and their local copies index by themselves (false: connect them by hand).
		LiveProviders bool `yaml:"live_providers"`
	} `yaml:"catalog"`

	// Limits keep the background work (catalog indexing, library scans, file probes) from
	// saturating the machine: it pauses while the machine is busy. See internal/kit/load.
	Limits struct {
		Enabled        bool    `yaml:"enabled"`
		Workers        int     `yaml:"workers"`         // CPUs used to parse release names (0 = all but one)
		CPUPressure    float64 `yaml:"cpu_pressure"`    // percent; 0 = not checked
		IOPressure     float64 `yaml:"io_pressure"`     // percent; 0 = not checked
		MemoryPressure float64 `yaml:"memory_pressure"` // percent; 0 = not checked
		MinFreeMB      int     `yaml:"min_free_mb"`     // memory available; 0 = not checked
	} `yaml:"limits"`
}

// List splits a comma separated setting.
func List(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// Defaults returns the configuration used when a key is missing.
func Defaults() Config {
	var c Config
	c.Mode = "serve"
	c.Catalog.PrebuiltURL = "https://github.com/macklus/arrgo/releases/download"
	c.Catalog.LiveProviders = true
	c.Limits.Enabled = true
	c.Limits.CPUPressure = 60
	c.Limits.IOPressure = 50
	c.Limits.MemoryPressure = 20
	c.Limits.MinFreeMB = 256
	c.Listen = ":7890"
	c.LogLevel = "info"
	c.ConfigDir = "/config"
	c.DataDir = "/data"
	c.Scan.IntervalMin = 0 // imports update the library; scans run at start, on demand or with watch
	c.Images.Mode = "ref"
	c.Engine.TickSeconds = 15
	c.Engine.BacklogIntervalMin = 720
	c.Engine.NotifyWindowSec = 30
	c.Engine.StalledMin = 360
	c.Index.RetentionDays = 180
	c.Index.Identify.LivePerMinute = 20
	c.Index.Identify.RetryDays = 7
	c.Backup.Keep = 7
	c.Backup.CatalogKeep = 1
	c.Recycle.Days = 7
	c.Login.MaxAttempts = 10
	c.Login.WindowMin = 15
	c.Metanode.Providers = "tmdb"
	c.Metanode.IntervalMin = 1440
	c.Metanode.FullEveryDays = 7
	c.Metanode.TMDB.MinPopularity = 5
	c.Metanode.MusicBrainz.Types = "Album,EP"
	c.Metanode.OpenLibrary.RequireCover = true
	c.Metanode.OpenLibrary.MaxChanges = 2000
	c.Metanode.IMDb.MinVotes = 1000
	c.Metadata.FeedSyncMin = 360
	return c
}

// Load reads the YAML over the defaults, applies ARRGO_* overrides and validates.
// A missing file is not an error: defaults and environment are used.
func Load(path string) (Config, error) {
	c := Defaults()
	b, err := os.ReadFile(path)
	switch {
	case err == nil:
		if err := yaml.Unmarshal(b, &c); err != nil {
			return c, fmt.Errorf("parse %s: %w", path, err)
		}
	case os.IsNotExist(err):
	default:
		return c, fmt.Errorf("read %s: %w", path, err)
	}
	if err := ApplyEnv(&c, os.Environ()); err != nil {
		return c, err
	}
	return c, c.Validate()
}

// Validate checks values that would break start-up.
func (c Config) Validate() error {
	if c.Mode != "serve" && c.Mode != "metanode" {
		return fmt.Errorf("mode %q: must be serve or metanode", c.Mode)
	}
	if c.Mode == "metanode" {
		if len(c.MetanodeProviders()) == 0 {
			return errors.New("metanode.providers: name at least one provider")
		}
		for _, p := range c.MetanodeProviders() {
			if !slices.Contains(MetaProviders, p) {
				return fmt.Errorf("metanode.providers: %q is not one of %s", p, strings.Join(MetaProviders, ", "))
			}
		}
	}
	for _, p := range c.Profiles {
		if err := p.Validate(); err != nil {
			return fmt.Errorf("profile %s: %w", p.Name, err)
		}
	}
	return nil
}

// ApplyEnv overrides scalar keys from ARRGO_<PATH> variables, where PATH is the YAML
// path in upper case joined by underscores: ARRGO_LISTEN, ARRGO_SOLVER_URL,
// ARRGO_TMDB_API_KEY, ARRGO_SCAN_INTERVAL_MIN... Lists cannot be overridden.
func ApplyEnv(c *Config, environ []string) error {
	env := map[string]string{}
	for _, kv := range environ {
		k, v, ok := strings.Cut(kv, "=")
		if ok && strings.HasPrefix(k, "ARRGO_") {
			env[k] = v
		}
	}
	return applyEnv(reflect.ValueOf(c).Elem(), "ARRGO", env)
}

func applyEnv(v reflect.Value, prefix string, env map[string]string) error {
	t := v.Type()
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		tag := strings.Split(f.Tag.Get("yaml"), ",")[0]
		if tag == "" || tag == "-" {
			continue
		}
		name := prefix + "_" + strings.ToUpper(tag)
		fv := v.Field(i)
		if fv.Kind() == reflect.Struct {
			if err := applyEnv(fv, name, env); err != nil {
				return err
			}
			continue
		}
		raw, ok := env[name]
		if !ok {
			continue
		}
		switch fv.Kind() {
		case reflect.String:
			fv.SetString(raw)
		case reflect.Bool:
			b, err := strconv.ParseBool(raw)
			if err != nil {
				return fmt.Errorf("%s: %w", name, err)
			}
			fv.SetBool(b)
		case reflect.Int, reflect.Int64:
			n, err := strconv.ParseInt(raw, 10, 64)
			if err != nil {
				return fmt.Errorf("%s: %w", name, err)
			}
			fv.SetInt(n)
		case reflect.Float64:
			f, err := strconv.ParseFloat(raw, 64)
			if err != nil {
				return fmt.Errorf("%s: %w", name, err)
			}
			fv.SetFloat(f)
		}
	}
	return nil
}

// EnvKeys lists every ARRGO_* variable understood by ApplyEnv (for documentation and tests).
func EnvKeys() []string {
	var out []string
	var walk func(t reflect.Type, prefix string)
	walk = func(t reflect.Type, prefix string) {
		for i := 0; i < t.NumField(); i++ {
			f := t.Field(i)
			tag := strings.Split(f.Tag.Get("yaml"), ",")[0]
			if tag == "" || tag == "-" {
				continue
			}
			name := prefix + "_" + strings.ToUpper(tag)
			switch f.Type.Kind() {
			case reflect.Struct:
				walk(f.Type, name)
			case reflect.String, reflect.Bool, reflect.Int, reflect.Int64, reflect.Float64:
				out = append(out, name)
			}
		}
	}
	walk(reflect.TypeOf(Config{}), "ARRGO")
	return out
}

// MetaProviders are the metadata providers a metanode can maintain.
var MetaProviders = []string{"tmdb", "musicbrainz", "openlibrary", "imdb"}

// MetanodeProviders returns the providers listed in metanode.providers.
func (c Config) MetanodeProviders() []string {
	var out []string
	for _, p := range strings.FieldsFunc(c.Metanode.Providers, func(r rune) bool { return r == ',' || r == ' ' }) {
		p = strings.ToLower(p)
		if !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	return out
}

// DBPath is the path of one of the SQLite databases.
func (c Config) DBPath(name string) string { return filepath.Join(c.ConfigDir, "db", name+".db") }

// CatalogBackupDir is the folder of the local catalogs' backups.
func (c Config) CatalogBackupDir() string {
	if c.Backup.CatalogDir != "" {
		return c.Backup.CatalogDir
	}
	return filepath.Join(c.ConfigDir, "backups", "catalogs")
}

// MetaDir is the folder of the local catalogs.
func (c Config) MetaDir() string {
	if c.Catalog.Dir != "" {
		return c.Catalog.Dir
	}
	return filepath.Join(c.ConfigDir, "meta")
}

// MetaPath is the path of a local catalog's database.
func (c Config) MetaPath(name string) string {
	return filepath.Join(c.MetaDir(), "meta-"+name+".db")
}

// EnsureDirs creates the /config and /data layout.
func (c Config) EnsureDirs() error {
	for _, d := range []string{"db", "meta", "telegram", "keys", "packs/incoming", "packs/outgoing", "backups", "scripts", "tools"} {
		if err := os.MkdirAll(filepath.Join(c.ConfigDir, d), 0o750); err != nil {
			return fmt.Errorf("create %s: %w", d, err)
		}
	}
	if err := os.MkdirAll(c.MetaDir(), 0o750); err != nil {
		return fmt.Errorf("create %s: %w", c.MetaDir(), err)
	}
	for _, d := range []string{"downloads/torrent", "downloads/usenet", "downloads/telegram", "downloads/http",
		"media/movies", "media/tv", "media/music", "media/books", ".tmp/unpack", ".recycle"} {
		if err := os.MkdirAll(filepath.Join(c.DataDir, d), 0o755); err != nil {
			return fmt.Errorf("create %s: %w", d, err)
		}
	}
	return nil
}
