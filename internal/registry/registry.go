package registry

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"sync"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/download"
	"github.com/macklus/arrgo/internal/download/qbit"
	"github.com/macklus/arrgo/internal/download/usenet"
	"github.com/macklus/arrgo/internal/indexer"
	"github.com/macklus/arrgo/internal/notify"
	"github.com/macklus/arrgo/internal/notify/mediaserver"
	"github.com/macklus/arrgo/internal/source/rss"
	"github.com/macklus/arrgo/internal/source/torznab"
	"github.com/macklus/arrgo/internal/store"
)

// Tester is implemented by components that can check their settings.
type Tester interface {
	Test(ctx context.Context) error
}

// ClientBuilder builds a download client of a type registered later (e.g. telegram).
type ClientBuilder func(c store.Component) (core.Downloader, error)

// Registry builds and caches components.
type Registry struct {
	App   store.App
	Fetch core.Fetcher
	Log   *slog.Logger
	// Extra builders by type, for packages that cannot be imported here.
	ClientBuilders map[string]ClientBuilder
	SourceBuilders map[string]indexer.Factory
	// ScriptDir is the folder script notifiers may run programs from.
	ScriptDir string
	// Always are clients that exist without settings (direct HTTP downloads).
	Always func() []core.Downloader

	mu      sync.Mutex
	router  *download.Router
	servers []core.MediaServer
	seedRem bool
	built   bool
}

// Invalidate drops the cached clients and media servers (after settings change).
func (r *Registry) Invalidate() {
	r.mu.Lock()
	r.built = false
	r.mu.Unlock()
}

func (r *Registry) build() {
	ctx := context.Background()
	router := &download.Router{}
	seedRem := false
	if comps, err := r.App.Components(ctx, store.TableClients); err == nil {
		// Lower priority value first.
		sortByPriority(comps)
		for _, c := range comps {
			if !c.Enabled {
				continue
			}
			d, err := r.Client(c)
			if err != nil {
				r.Log.Warn("download client not usable", "client", c.Name, "err", err)
				continue
			}
			if c.Type == "qbittorrent" && c.Bool("remove_after_seeding") {
				seedRem = true
			}
			router.Clients = append(router.Clients, d)
		}
	}
	if r.Always != nil {
		router.Clients = append(router.Clients, r.Always()...)
	}
	var servers []core.MediaServer
	if comps, err := r.App.Components(ctx, store.TableMediaServers); err == nil {
		for _, c := range comps {
			if !c.Enabled {
				continue
			}
			s, err := MediaServer(c)
			if err != nil {
				r.Log.Warn("media server not usable", "server", c.Name, "err", err)
				continue
			}
			servers = append(servers, s)
		}
	}
	r.router, r.servers, r.seedRem, r.built = router, servers, seedRem, true
}

func sortByPriority(cs []store.Component) {
	for i := 1; i < len(cs); i++ {
		for j := i; j > 0 && cs[j].Interval < cs[j-1].Interval; j-- {
			cs[j], cs[j-1] = cs[j-1], cs[j]
		}
	}
}

// Router returns the download router.
func (r *Registry) Router() *download.Router {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.built {
		r.build()
	}
	return r.router
}

// MediaServers returns the enabled media servers.
func (r *Registry) MediaServers() []core.MediaServer {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.built {
		r.build()
	}
	return r.servers
}

// RemoveAfterSeeding reports whether some torrent client asks for removal after seeding.
func (r *Registry) RemoveAfterSeeding() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.built {
		r.build()
	}
	return r.seedRem
}

func floatOf(s string) float64 { f, _ := strconv.ParseFloat(strings.TrimSpace(s), 64); return f }

// Client builds a download client.
func (r *Registry) Client(c store.Component) (core.Downloader, error) {
	switch c.Type {
	case "qbittorrent":
		if c.Get("url") == "" {
			return nil, errors.New("url is required")
		}
		var maps []download.PathMap
		maps = download.ParsePathMaps(c.Get("path_map"))
		return &qbit.Client{Label: c.Name, URL: c.Get("url"), Username: c.Get("username"), Password: c.Get("password"),
			Category: c.Get("category"), SavePath: c.Get("save_path"), RatioMax: floatOf(c.Get("ratio")),
			SeedMin: c.Int("seed_minutes", 0), PathMaps: maps, Fetch: r.Fetch}, nil
	case "sabnzbd":
		if c.Get("url") == "" || c.Get("api_key") == "" {
			return nil, errors.New("url and api key are required")
		}
		return &usenet.SABnzbd{Label: c.Name, URL: c.Get("url"), APIKey: c.Get("api_key"), Category: c.Get("category"),
			PathMaps: download.ParsePathMaps(c.Get("path_map")), Fetch: r.Fetch}, nil
	case "nzbget":
		if c.Get("url") == "" {
			return nil, errors.New("url is required")
		}
		return &usenet.NZBGet{Label: c.Name, URL: c.Get("url"), User: c.Get("username"), Password: c.Get("password"),
			Category: c.Get("category"), PathMaps: download.ParsePathMaps(c.Get("path_map")), Fetch: r.Fetch}, nil
	}
	if b, ok := r.ClientBuilders[c.Type]; ok {
		return b(c)
	}
	return nil, fmt.Errorf("unknown download client type %q", c.Type)
}

// MediaServer builds a media server.
func MediaServer(c store.Component) (core.MediaServer, error) {
	if c.Get("url") == "" {
		return nil, errors.New("url is required")
	}
	maps := mediaserver.ParsePathMaps(c.Get("path_map"))
	switch c.Type {
	case "jellyfin", "emby":
		return &mediaserver.Jellyfin{Label: c.Name, BaseURL: c.Get("url"), APIKey: c.Get("token"), Maps: maps, Emby: c.Type == "emby"}, nil
	case "plex":
		return &mediaserver.Plex{Label: c.Name, BaseURL: c.Get("url"), Token: c.Get("token"), Maps: maps}, nil
	case "kodi":
		return &mediaserver.Kodi{Label: c.Name, BaseURL: c.Get("url"), User: c.Get("user"), Password: c.Get("password"), Audio: c.Bool("audio"), Maps: maps}, nil
	}
	return nil, fmt.Errorf("unknown media server type %q", c.Type)
}

func intList(s string) []int {
	var out []int
	for _, p := range strings.Split(s, ",") {
		if n, err := strconv.Atoi(strings.TrimSpace(p)); err == nil {
			out = append(out, n)
		}
	}
	return out
}

// SourceFactories returns the builders the indexer uses.
func (r *Registry) SourceFactories() map[string]indexer.Factory {
	f := map[string]indexer.Factory{
		"torznab": func(c store.Component) (core.Source, error) { return r.torznab(c, false) },
		"newznab": func(c store.Component) (core.Source, error) { return r.torznab(c, true) },
		"rss": func(c store.Component) (core.Source, error) {
			if c.Get("url") == "" {
				return nil, errors.New("url is required")
			}
			return &rss.Source{ID: c.ID, Label: c.Name, URL: c.Get("url"), Usenet: c.Bool("usenet"), Fetch: r.Fetch}, nil
		},
	}
	for k, b := range r.SourceBuilders {
		f[k] = b
	}
	return f
}

func (r *Registry) torznab(c store.Component, usenet bool) (core.Source, error) {
	if c.Get("url") == "" {
		return nil, errors.New("url is required")
	}
	return &torznab.Source{ID: c.ID, Label: c.Name, URL: c.Get("url"), APIKey: c.Get("api_key"),
		Categories: intList(c.Get("categories")), Usenet: usenet, Fetch: r.Fetch}, nil
}

// Test builds a component from unsaved settings and checks it.
func (r *Registry) Test(ctx context.Context, table string, c store.Component) error {
	var obj any
	var err error
	switch table {
	case store.TableClients:
		obj, err = r.Client(c)
	case store.TableMediaServers:
		obj, err = MediaServer(c)
	case store.TableNotifiers:
		return notify.Test(ctx, c, r.ScriptDir)
	case store.TableSources:
		f, ok := r.SourceFactories()[c.Type]
		if !ok {
			return fmt.Errorf("unknown source type %q", c.Type)
		}
		var src core.Source
		src, err = f(c)
		if err == nil {
			if t, ok := src.(Tester); ok {
				return t.Test(ctx)
			}
			_, _, err = src.Poll(ctx, "")
			return err
		}
	default:
		return fmt.Errorf("nothing to test in %s", table)
	}
	if err != nil {
		return err
	}
	if t, ok := obj.(Tester); ok {
		return t.Test(ctx)
	}
	return nil
}
