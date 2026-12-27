package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/media"
	"github.com/macklus/arrgo/internal/store"
)

// ImportFile imports one file from anywhere (manual import) as the file of an entity,
// renamed like an automatic import. It returns the destination path.
func (e *Engine) ImportFile(ctx context.Context, entityID int64, src, quality string) (string, error) {
	info, err := os.Stat(src)
	if err != nil {
		return "", err
	}
	if info.IsDir() {
		return "", errors.New("pick a file, not a folder")
	}
	t, err := e.load(ctx, entityID)
	if err != nil {
		return "", err
	}
	var siblings []core.Entity
	if t.parent != nil {
		siblings, _ = e.App.Entities(ctx, store.EntityFilter{ParentID: t.parent.ID})
	}
	plan, err := t.handler.Plan(t.ent, t.parent, siblings, []string{src}, quality)
	if err != nil {
		return "", err
	}
	var dst string
	for _, pl := range plan {
		if pl.Src != src {
			continue
		}
		pl.EntityID = entityID
		dst = filepath.Join(t.root.Path, pl.Rel)
		old, upgraded, err := e.replaced(ctx, t, []core.Placement{pl})
		if err != nil {
			return "", err
		}
		if _, err := e.place(ctx, t, pl, dst, core.Release{}, upgraded[entityID]); err != nil {
			return "", err
		}
		if err := e.recycleOld(ctx, old); err != nil {
			return "", err
		}
	}
	if dst == "" {
		return "", errors.New("the file does not fit this item")
	}
	top := t.ent
	if t.parent != nil {
		top = *t.parent
	}
	if top.Path == "" {
		rel, _ := filepath.Rel(t.root.Path, dst)
		top.Path = media.TopFolder(rel, core.FolderDepth(t.handler))
		_, _ = e.App.SaveEntity(ctx, top)
	}
	if j, err := e.App.ActiveJob(ctx, entityID); err == nil && j.State == core.StateWanted {
		j.State, j.Error = core.StateImported, "imported by hand"
		_ = e.App.SaveJob(ctx, &j)
	}
	if e.Media != nil {
		e.Media.Queue(dst)
	}
	return dst, nil
}

// Rename is one planned move of the organise action.
type Rename struct {
	File store.LibraryFile
	From string
	To   string
}

// OrganizePlan lists the renames that would give the files of an entity (and its children)
// the names arrgo would use today. Nothing is touched.
func (e *Engine) OrganizePlan(ctx context.Context, topID int64) ([]Rename, error) {
	files, err := e.App.FilesForEntity(ctx, topID)
	if err != nil {
		return nil, err
	}
	var out []Rename
	for _, f := range files {
		t, err := e.load(ctx, f.EntityID)
		if err != nil {
			return nil, err
		}
		root, err := e.App.RootFolder(ctx, f.RootID)
		if err != nil {
			return nil, err
		}
		from := filepath.Join(root.Path, f.RelPath)
		ent := t.ent
		var parent *core.Entity
		if t.parent != nil {
			p := *t.parent
			p.Path = ""
			parent = &p
		} else {
			ent.Path = ""
		}
		plan, err := t.handler.Plan(ent, parent, nil, []string{from}, f.Quality)
		if err != nil || len(plan) == 0 {
			continue
		}
		to := filepath.Join(root.Path, plan[0].Rel)
		if to != from {
			out = append(out, Rename{File: f, From: from, To: to})
		}
	}
	return out, nil
}

// Organize applies OrganizePlan. Files only move inside their root folder.
func (e *Engine) Organize(ctx context.Context, topID int64) (int, error) {
	return e.organize(ctx, topID, true)
}

// OrganizeQuiet is Organize without media server notifications: for renaming a whole
// library, refreshed once from the media server afterwards.
func (e *Engine) OrganizeQuiet(ctx context.Context, topID int64) (int, error) {
	return e.organize(ctx, topID, false)
}

func (e *Engine) organize(ctx context.Context, topID int64, notify bool) (int, error) {
	plan, err := e.OrganizePlan(ctx, topID)
	if err != nil {
		return 0, err
	}
	done := 0
	for _, r := range plan {
		if _, err := os.Lstat(r.To); err == nil {
			return done, fmt.Errorf("%s already exists", r.To)
		}
		if err := os.MkdirAll(filepath.Dir(r.To), 0o755); err != nil {
			return done, err
		}
		if err := os.Rename(r.From, r.To); err != nil {
			return done, err
		}
		root, err := e.App.RootFolder(ctx, r.File.RootID)
		if err != nil {
			return done, err
		}
		rel, _ := filepath.Rel(root.Path, r.To)
		nf := r.File
		nf.ID, nf.RelPath = 0, rel
		if _, err := e.App.UpsertFile(ctx, nf); err != nil {
			return done, err
		}
		_ = e.App.DeleteFile(ctx, r.File.ID)
		removeEmptyDirs(filepath.Dir(r.From), root.Path)
		_ = e.App.AddHistory(ctx, r.File.EntityID, "renamed", filepath.Base(r.To), map[string]string{"from": r.From})
		done++
		if notify && e.Media != nil {
			e.Media.Queue(r.To)
		}
	}
	if done > 0 {
		if top, err := e.App.Entity(ctx, topID); err == nil && len(plan) > 0 {
			root, _ := e.App.RootFolder(ctx, plan[0].File.RootID)
			rel, _ := filepath.Rel(root.Path, plan[0].To)
			if h, err := e.Kinds.Get(top.Kind); err == nil {
				top.Path = media.TopFolder(rel, core.FolderDepth(h))
			}
			_, _ = e.App.SaveEntity(ctx, top)
		}
	}
	return done, nil
}

// removeEmptyDirs removes dir and its empty parents up to (not including) stop.
func removeEmptyDirs(dir, stop string) {
	for dir != stop && strings.HasPrefix(dir, stop) {
		entries, err := os.ReadDir(dir)
		if err != nil || len(entries) > 0 {
			return
		}
		if os.Remove(dir) != nil {
			return
		}
		dir = filepath.Dir(dir)
	}
}
