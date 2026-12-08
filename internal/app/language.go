package app

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/store"
	"github.com/macklus/arrgo/internal/web"
	"github.com/macklus/arrgo/internal/web/views"
)

// languageMu serialises library renames.
var languageMu sync.Mutex

// libraryLanguage returns the library language and the force mode ("" when not forced).
func (a *App) libraryLanguage(ctx context.Context) (lang, force string) {
	lang = a.Repo.Setting(ctx, web.SettingLanguage, "")
	if lang == "" {
		return "", ""
	}
	return lang, a.Repo.Setting(ctx, web.SettingForceLanguage, views.ForceNew)
}

// nameNew names items being added in the library language (both force modes apply to
// new items).
func (a *App) nameNew(e *core.Entity) {
	if _, force := a.libraryLanguage(context.Background()); force == "" {
		return
	}
	if t := e.Extra["local_title"]; t != "" {
		e.Extra["name_title"] = t
	}
}

// ApplyLanguage names existing movies and series in the library language and renames
// their folders and files, without notifying media servers (refresh them once afterwards).
// ids limits it to some top-level items (nil = the whole library). It returns the number
// of files renamed.
func (a *App) ApplyLanguage(ctx context.Context, ids []int64) (int, error) {
	lang, force := a.libraryLanguage(ctx)
	if force != views.ForceAll {
		return 0, nil
	}
	languageMu.Lock()
	defer languageMu.Unlock()
	var ents []core.Entity
	if ids == nil {
		for _, k := range []core.MediaKind{core.KindMovie, core.KindTV} {
			es, err := a.Repo.Entities(ctx, store.EntityFilter{Kind: k, ParentID: -1})
			if err != nil {
				return 0, err
			}
			ents = append(ents, es...)
		}
	} else {
		for _, id := range ids {
			if e, err := a.Repo.Entity(ctx, id); err == nil && e.ParentID == 0 && (e.Kind == core.KindMovie || e.Kind == core.KindTV) {
				ents = append(ents, e)
			}
		}
	}
	renamed, named := 0, 0
	for _, e := range ents {
		if ctx.Err() != nil {
			return renamed, ctx.Err()
		}
		id := e.IDs["tmdb"]
		if id == "" {
			continue
		}
		if e.Extra["local_language"] != lang || e.Extra["local_title"] == "" {
			title, err := a.TMDB.LocalTitle(ctx, e.Kind, id)
			var ra *core.RetryAfterError
			if errors.As(err, &ra) {
				time.Sleep(ra.After)
				title, err = a.TMDB.LocalTitle(ctx, e.Kind, id)
			}
			if err != nil {
				a.Log.Warn("library language: no translation", "title", e.Title, "err", err)
				continue
			}
			if e.Extra == nil {
				e.Extra = map[string]string{}
			}
			e.Extra["local_title"], e.Extra["local_language"] = title, lang
		}
		if t := e.Extra["local_title"]; t != "" && e.Extra["name_title"] != t {
			e.Extra["name_title"] = t
			if _, err := a.Repo.SaveEntity(ctx, e); err != nil {
				return renamed, err
			}
			named++
		}
		n, err := a.Engine.OrganizeQuiet(ctx, e.ID)
		renamed += n
		if err != nil {
			a.Log.Warn("library language: rename failed", "title", e.Title, "err", err)
		}
	}
	if named > 0 || renamed > 0 {
		a.Log.Info("library language applied", "language", lang, "items", named, "files_renamed", renamed)
	}
	return renamed, nil
}

// afterSetup scans the library folders chosen at setup, then renames the existing
// library when the language is forced for it. The folders of a kind whose local catalog is
// doing its first indexing (started in the setup) wait for it, so they are identified locally.
func (a *App) afterSetup(ctx context.Context) {
	roots, err := a.Repo.RootFolders(ctx, "")
	if err != nil {
		a.Log.Error("scan after setup", "err", err)
		return
	}
	var wg sync.WaitGroup
	for _, r := range roots {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if !a.waitCatalogs(ctx, r.Kind) {
				return
			}
			if _, err := a.Scanner.ScanRoot(ctx, r, ""); err != nil {
				a.Log.Warn("scan failed", "root", r.Path, "err", err)
			}
		}()
	}
	wg.Wait()
	if n, err := a.ApplyLanguage(ctx, nil); err != nil {
		a.Log.Warn("library language", "err", err)
	} else if n > 0 {
		a.Log.Info("existing library renamed: refresh Plex or Jellyfin now", "files", n)
	}
}
