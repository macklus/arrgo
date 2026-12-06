// Package config carga /config/config.yaml. Rutas por defecto pensadas para Docker.
package config

import (
	"fmt"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"

	"github.com/jpandres/arrgo/internal/quality"
)

type Config struct {
	Mode         string `yaml:"mode"` // serve | metanode
	Listen       string `yaml:"listen"`
	SecureCookie bool   `yaml:"secure_cookie"` // true si se sirve por HTTPS (proxy inverso)

	ConfigDir string `yaml:"config_dir"` // /config
	DataDir   string `yaml:"data_dir"`   // /data

	Solver struct {
		URL string `yaml:"url"` // http://trawl:8191/v1 (API compatible FlareSolverr)
	} `yaml:"solver"`

	Profiles    []quality.Profile `yaml:"profiles"`
	RootFolders []struct {
		Kind    string `yaml:"kind"`
		Path    string `yaml:"path"`
		Profile string `yaml:"profile"`
	} `yaml:"root_folders"`

	MediaServers []struct {
		Type    string `yaml:"type"` // plex | jellyfin | emby
		URL     string `yaml:"url"`
		Token   string `yaml:"token"`
		PathMap []struct {
			From string `yaml:"from"`
			To   string `yaml:"to"`
		} `yaml:"path_map"`
	} `yaml:"media_servers"`

	Scan struct {
		IntervalMin int  `yaml:"interval_min"`
		Watch       bool `yaml:"watch"` // fsnotify; desactivar en NFS/SMB
	} `yaml:"scan"`

	Images struct {
		Mode string `yaml:"mode"` // ref (solo referencias) | proxy | cache
	} `yaml:"images"`
}

func Defaults() Config {
	var c Config
	c.Mode = "serve"
	c.Listen = ":7878"
	c.ConfigDir = "/config"
	c.DataDir = "/data"
	c.Scan.IntervalMin = 360
	c.Images.Mode = "ref"
	return c
}

// Load lee el YAML sobre los valores por defecto y valida los perfiles.
func Load(path string) (Config, error) {
	c := Defaults()
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return c, nil
		}
		return c, err
	}
	if err := yaml.Unmarshal(b, &c); err != nil {
		return c, fmt.Errorf("%s: %w", path, err)
	}
	for _, p := range c.Profiles {
		if err := p.Validate(); err != nil {
			return c, fmt.Errorf("perfil %s: %w", p.Name, err)
		}
	}
	return c, nil
}

func (c Config) DBPath(name string) string { return filepath.Join(c.ConfigDir, "db", name+".db") }
func (c Config) MetaPath(name string) string {
	return filepath.Join(c.ConfigDir, "meta", "meta-"+name+".db")
}

// EnsureDirs crea la estructura de /config y /data.
func (c Config) EnsureDirs() error {
	dirs := []string{"db", "meta", "telegram", "keys", "packs/incoming", "packs/outgoing", "backups", "logs"}
	for _, d := range dirs {
		if err := os.MkdirAll(filepath.Join(c.ConfigDir, d), 0o750); err != nil {
			return err
		}
	}
	for _, d := range []string{"downloads/torrent", "downloads/usenet", "downloads/telegram", "downloads/http", ".tmp/unpack"} {
		if err := os.MkdirAll(filepath.Join(c.DataDir, d), 0o755); err != nil {
			return err
		}
	}
	return nil
}
