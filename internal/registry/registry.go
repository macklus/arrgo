package registry

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/download"
	"github.com/macklus/arrgo/internal/indexer"
	"github.com/macklus/arrgo/internal/notify"
	"github.com/macklus/arrgo/internal/notify/mediaserver"
	"github.com/macklus/arrgo/internal/source"
	"github.com/macklus/arrgo/internal/store"
)

// Tester is implemented by components that can check their settings.
type Tester interface {
	Test(ctx context.Context) error
}

// Registry builds and caches components.
type Registry struct {
	App   store.App
	Fetch core.Fetcher
	Log   *slog.Logger
	// ScriptDir is the folder script notifiers may run programs from.
	ScriptDir string
	// SourceDeps and DownloadDeps are handed to the source and download module constructors.
	SourceDeps   source.Deps
	DownloadDeps download.Deps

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
	for _, t := range Downloads {
		if !t.Builtin {
			continue
		}
		d, err := t.New(r.DownloadDeps, store.Component{Name: t.Label, Type: t.Name})
		if err != nil {
			r.Log.Debug("built-in download module not usable", "module", t.Name, "err", err)
			continue
		}
		router.Clients = append(router.Clients, d)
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

// Client builds a configured download module.
func (r *Registry) Client(c store.Component) (core.Downloader, error) {
	for _, t := range Downloads {
		if t.Name == c.Type && !t.Builtin {
			return t.New(r.DownloadDeps, c)
		}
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

// SourceFactories returns the builders the indexer uses, by source type.
func (r *Registry) SourceFactories() map[string]indexer.Factory {
	f := map[string]indexer.Factory{}
	for _, t := range Sources {
		f[t.Name] = func(c store.Component) (core.Source, error) { return t.New(r.SourceDeps, c) }
	}
	return f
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
