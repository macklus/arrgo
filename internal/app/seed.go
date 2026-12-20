package app

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/kit/config"
	"github.com/macklus/arrgo/internal/search/quality"
	"github.com/macklus/arrgo/internal/store"
)

// DefaultProfiles are created when neither the database nor config.yaml has profiles.
func DefaultProfiles() []quality.Profile {
	return []quality.Profile{
		{Name: "HD movies", Kind: "movie", Qualities: []string{"WEBDL-720p", "Bluray-720p", "WEBRip-1080p", "WEBDL-1080p", "Bluray-1080p"},
			Min: "WEBDL-720p", Max: "Bluray-1080p", Upgrades: true, Prefer: quality.Preferences{Blocked: []string{"CAM", "TS", "TELESYNC", "HDCAM"}}},
		{Name: "HD TV", Kind: "tv", Qualities: []string{"HDTV-720p", "WEBRip-720p", "WEBDL-720p", "HDTV-1080p", "WEBRip-1080p", "WEBDL-1080p", "Bluray-1080p"},
			Min: "HDTV-720p", Max: "Bluray-1080p", Cutoff: "WEBDL-1080p", Upgrades: true},
		{Name: "Lossless", Kind: "music", Qualities: quality.MusicScale, Min: "MP3-320", Max: "FLAC-24bit", Cutoff: "FLAC", Upgrades: true},
		{Name: "Ebooks", Kind: "book", Qualities: quality.BookScale, Min: "pdf", Max: "epub", Upgrades: true},
		gamesProfile(),
	}
}

// gamesProfile takes any complete release and never replaces it by itself: updates,
// patches, DLC and trainers are not games.
func gamesProfile() quality.Profile {
	return quality.Profile{Name: "Games", Kind: "game", Qualities: quality.GameScale, Min: "Repack", Max: "Verified",
		Prefer: quality.Preferences{Blocked: []string{"Update", "Patch", "Crackfix", "Hotfix", "DLC", "Trainer", "OST", "Soundtrack"}}}
}

// Seed fills empty settings tables from config.yaml, or with defaults. Tables that already
// have rows are never touched: after the first start the web is the source of truth.
func Seed(ctx context.Context, a store.App, cfg config.Config) error {
	ps, err := a.Profiles(ctx)
	if err != nil {
		return err
	}
	if len(ps) == 0 {
		src := cfg.Profiles
		if len(src) == 0 {
			src = DefaultProfiles()
		}
		for _, p := range src {
			if _, err := a.SaveProfile(ctx, store.Profile{Profile: p}); err != nil {
				return fmt.Errorf("seed profile %s: %w", p.Name, err)
			}
		}
		if ps, err = a.Profiles(ctx); err != nil {
			return err
		}
	}
	// Games came after the first release: an existing install without a games profile gets
	// the default one (its root folder is added in Settings → Root folders or the setup).
	hasGames := false
	for _, p := range ps {
		hasGames = hasGames || p.Kind == "game"
	}
	if !hasGames {
		if _, err := a.SaveProfile(ctx, store.Profile{Profile: gamesProfile()}); err != nil {
			return fmt.Errorf("seed games profile: %w", err)
		}
		if ps, err = a.Profiles(ctx); err != nil {
			return err
		}
	}
	byName := map[string]int64{}
	byKind := map[string]int64{}
	for _, p := range ps {
		byName[p.Name] = p.ID
		if _, ok := byKind[p.Kind]; !ok {
			byKind[p.Kind] = p.ID
		}
	}
	roots, err := a.RootFolders(ctx, "")
	if err != nil {
		return err
	}
	if len(roots) == 0 {
		src := cfg.RootFolders
		if len(src) == 0 {
			for _, k := range []struct{ kind, dir string }{{"movie", "movies"}, {"tv", "tv"}, {"music", "music"}, {"book", "books"}, {"game", "games"}} {
				src = append(src, config.RootFolder{Kind: k.kind, Path: filepath.Join(cfg.DataDir, "media", k.dir)})
			}
		}
		for _, r := range src {
			pid := byName[r.Profile]
			if pid == 0 {
				pid = byKind[r.Kind]
			}
			if _, err := a.SaveRootFolder(ctx, store.RootFolder{Kind: core.MediaKind(r.Kind), Path: r.Path, ProfileID: pid}); err != nil {
				return fmt.Errorf("seed root folder %s: %w", r.Path, err)
			}
		}
	}
	servers, err := a.Components(ctx, store.TableMediaServers)
	if err != nil {
		return err
	}
	if len(servers) == 0 {
		for i, ms := range cfg.MediaServers {
			name := ms.Name
			if name == "" {
				name = fmt.Sprintf("%s-%d", ms.Type, i+1)
			}
			var maps []string
			for _, m := range ms.PathMap {
				maps = append(maps, m.From+"="+m.To)
			}
			c := store.Component{Name: name, Type: ms.Type, Enabled: ms.Token != "" || ms.Type == "kodi", Config: map[string]string{
				"url": ms.URL, "token": ms.Token, "user": ms.User, "password": ms.Pass, "path_map": strings.Join(maps, "\n")}}
			if _, err := a.SaveComponent(ctx, store.TableMediaServers, c); err != nil {
				return fmt.Errorf("seed media server %s: %w", name, err)
			}
		}
	}
	return nil
}
