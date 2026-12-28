package library

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/macklus/arrgo/internal/catalog"
	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/kit/load"
	"github.com/macklus/arrgo/internal/kit/textnorm"
	"github.com/macklus/arrgo/internal/media"
	"github.com/macklus/arrgo/internal/store"
)

// Resolver looks entities up in the metadata providers (catalog.Chain).
type Resolver interface {
	Available(k core.MediaKind) bool
	Lookup(ctx context.Context, q core.Query) ([]core.Entity, error)
	Get(ctx context.Context, kind core.MediaKind, id string) (*core.Entity, error)
}

// Prober reads the real quality of a file (ffprobe); see engine.Prober.
type Prober interface {
	Probe(ctx context.Context, path, claimed string) (summary, real string, err error)
}

// Report summarises one scan.
type Report struct {
	Root        string
	Added       int
	Changed     int
	Removed     int
	Moved       int
	Unchanged   int
	Unmapped    int
	NewEntities int
	// Unreadable counts the folders that could not be read: their recorded files were left
	// as they were instead of being taken as removed.
	Unreadable int
	// Left counts the new or changed files left for the next scan by a limit on the items
	// explored (LeftItems: their titles' folders).
	Left, LeftItems int
	// Failed counts the files that could not be recorded (a busy database...): they are
	// tried again by the next scan.
	Failed   int
	Duration time.Duration
	// Error is why the scan failed (an unmounted disk...); nothing was changed then.
	Error string
}

func (r Report) String() string {
	if r.Error != "" {
		return r.Root + ": scan failed: " + r.Error
	}
	s := fmt.Sprintf("%s: %d added, %d changed, %d removed, %d moved, %d unchanged, %d unmapped, %d new items in %s",
		r.Root, r.Added, r.Changed, r.Removed, r.Moved, r.Unchanged, r.Unmapped, r.NewEntities, r.Duration.Round(time.Millisecond))
	if r.Unreadable > 0 {
		s += fmt.Sprintf(" (%d unreadable folders left as they were)", r.Unreadable)
	}
	if r.LeftItems > 0 {
		s += fmt.Sprintf("; %d more items (%d files) left for the next scan", r.LeftItems, r.Left)
	}
	if r.Failed > 0 {
		s += fmt.Sprintf("; %d files not recorded, tried again next time", r.Failed)
	}
	return s
}

// Scanner keeps library_files in step with the root folders. It never touches files.
type Scanner struct {
	App   store.App
	Kinds media.Registry
	Meta  Resolver // nil = no lookups: unknown folders become entities from their names
	Probe Prober
	Log   *slog.Logger
	// Guard pauses the scans and probes while the machine is busy (nil = never).
	Guard *load.Guard
	// Changed is called with the top-level entities whose files changed (to create jobs).
	Changed func(ctx context.Context, ids []int64)
	// MonitorNew says whether items found on disk are monitored (nil = yes).
	MonitorNew func() bool
	// Hold says whether the periodic scans skip the root folders of a kind for now (nil =
	// never): a local catalog of that kind is doing its first indexing, and scanning before it
	// ends would leave folders unidentified.
	Hold func(k core.MediaKind) bool

	mu        sync.Mutex
	running   map[int64]bool
	active    map[string]*Activity // scans and probes running, by root id and step
	last      map[int64]Report
	postponed map[int64]bool // root folders skipped by Hold, scanned by ScanPostponed
}

// Activity is a scan or a probe pass running on a root folder.
type Activity struct {
	Root    string // the root folder's path
	Probing bool   // reading the real quality of the files (ffprobe), after a scan
	Done    int    // files handled so far
	Total   int    // files to handle (0 = still listing the folder)
}

// Active lists the scans and probe passes running now.
func (s *Scanner) Active() []Activity {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Activity, 0, len(s.active))
	for _, a := range s.active {
		out = append(out, *a)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Root != out[j].Root {
			return out[i].Root < out[j].Root
		}
		return !out[i].Probing
	})
	return out
}

// track records an activity; the returned functions set its total, count a file and end it.
func (s *Scanner) track(root store.RootFolder, probing bool) (total func(int), step func(), end func()) {
	key := fmt.Sprintf("%d/%v", root.ID, probing)
	a := &Activity{Root: root.Path, Probing: probing}
	s.mu.Lock()
	if s.active == nil {
		s.active = map[string]*Activity{}
	}
	s.active[key] = a
	s.mu.Unlock()
	return func(n int) { s.mu.Lock(); a.Total = n; s.mu.Unlock() },
		func() { s.mu.Lock(); a.Done++; s.mu.Unlock() },
		func() { s.mu.Lock(); delete(s.active, key); s.mu.Unlock() }
}

// ScanPostponed scans the root folders a scan skipped because of Hold and that are no
// longer held (called when a catalog's first indexing ends).
func (s *Scanner) ScanPostponed(ctx context.Context) {
	roots, err := s.App.RootFolders(ctx, "")
	if err != nil {
		s.Log.Error("scan", "err", err)
		return
	}
	for _, r := range roots {
		s.mu.Lock()
		due := s.postponed[r.ID] && (s.Hold == nil || !s.Hold(r.Kind))
		if due {
			delete(s.postponed, r.ID)
		}
		s.mu.Unlock()
		if !due {
			continue
		}
		s.Log.Info("postponed scan starts: the catalog's first indexing ended", "root", r.Path, "kind", r.Kind)
		if _, err := s.ScanRoot(ctx, r, ""); err != nil {
			s.Log.Warn("scan failed", "root", r.Path, "err", err)
		}
	}
}

func (s *Scanner) monitorNew() bool { return s.MonitorNew == nil || s.MonitorNew() }

// Last returns the report of the last scan of every root folder.
func (s *Scanner) Last() map[int64]Report {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[int64]Report{}
	for k, v := range s.last {
		out[k] = v
	}
	return out
}

// ScanAll scans every root folder.
func (s *Scanner) ScanAll(ctx context.Context) []Report { return s.ScanAllLimit(ctx, 0) }

// ScanAllLimit scans every root folder, exploring at most maxItems new or changed items
// (titles: a movie's or a series' folder) in each one (0 = all); the rest is left for the
// next scan.
func (s *Scanner) ScanAllLimit(ctx context.Context, maxItems int) []Report {
	roots, err := s.App.RootFolders(ctx, "")
	if err != nil {
		s.Log.Error("scan", "err", err)
		return nil
	}
	var out []Report
	for _, r := range roots {
		if s.Hold != nil && s.Hold(r.Kind) {
			s.Log.Info("scan postponed until the catalog's first indexing ends", "root", r.Path, "kind", r.Kind)
			s.mu.Lock()
			if s.postponed == nil {
				s.postponed = map[int64]bool{}
			}
			s.postponed[r.ID] = true
			s.mu.Unlock()
			continue
		}
		rep, err := s.ScanRootLimit(ctx, r, "", maxItems)
		if err != nil {
			s.Log.Warn("scan failed", "root", r.Path, "err", err)
			continue
		}
		out = append(out, rep)
	}
	return out
}

// ScanPath scans the root folder that contains path, limited to the path's top folder.
func (s *Scanner) ScanPath(ctx context.Context, path string) error {
	roots, err := s.App.RootFolders(ctx, "")
	if err != nil {
		return err
	}
	for _, r := range roots {
		rel, err := filepath.Rel(r.Path, path)
		if err != nil || strings.HasPrefix(rel, "..") {
			continue
		}
		sub := strings.SplitN(filepath.ToSlash(rel), "/", 2)[0]
		if sub == "." {
			sub = ""
		}
		_, err = s.ScanRoot(ctx, r, sub)
		return err
	}
	return fmt.Errorf("%s is not inside a root folder", path)
}

// ScanRoot scans one root folder, or only its sub folder when sub is set.
func (s *Scanner) ScanRoot(ctx context.Context, root store.RootFolder, sub string) (Report, error) {
	return s.ScanRootLimit(ctx, root, sub, 0)
}

// Changes of a scan are handed on (Changed: jobs, searches) every changedBatch items, not
// only at its end: a long scan cut by a restart does not lose them. A scan gives up after
// maxFailedInARow files in a row could not be recorded.
const (
	changedBatch    = 100
	maxFailedInARow = 20
)

// ScanRootLimit is ScanRoot exploring at most maxItems new or changed items (titles: the
// folder of a movie, a series, an album...; 0 = all). The files of the others are left as
// they are for the next scan; removed files are handled in full.
func (s *Scanner) ScanRootLimit(ctx context.Context, root store.RootFolder, sub string, maxItems int) (rep Report, err error) {
	rep = Report{Root: root.Path}
	start := time.Now()
	s.mu.Lock()
	if s.running == nil {
		s.running, s.last = map[int64]bool{}, map[int64]Report{}
	}
	if s.running[root.ID] {
		s.mu.Unlock()
		return Report{Root: root.Path}, fmt.Errorf("a scan of %s is already running", root.Path)
	}
	s.running[root.ID] = true
	s.mu.Unlock()
	setTotal, step, end := s.track(root, false)
	defer end()
	defer func() {
		s.mu.Lock()
		delete(s.running, root.ID)
		if err != nil {
			rep.Error = err.Error()
		}
		if sub == "" || err != nil {
			s.last[root.ID] = rep
		}
		s.mu.Unlock()
	}()

	h, err := s.Kinds.Get(root.Kind)
	if err != nil {
		return rep, err
	}
	walkRoot := root.Path
	if sub != "" {
		walkRoot = filepath.Join(root.Path, sub)
	}
	// An unmounted disk is an empty folder (or none): refuse to scan it rather than take the
	// whole library as deleted, which would also search everything again.
	if ents, err := os.ReadDir(root.Path); err != nil {
		return rep, fmt.Errorf("root folder %s is not reachable: %w", root.Path, err)
	} else if len(ents) == 0 && s.App.CountFilesInRoot(ctx, root.ID) > 0 {
		return rep, fmt.Errorf("root folder %s is empty but has recorded files: is its disk mounted? Nothing was marked missing", root.Path)
	}
	keep := func(name string, size int64) bool { return h.MediaFile(name, size) }
	var list Listing
	if _, err := os.Stat(walkRoot); sub != "" && os.IsNotExist(err) {
		// The sub folder is gone (deleted or renamed): its files are removed or moved.
	} else if list, err = WalkPaced(ctx, walkRoot, keep, s.Guard.Throttle); err != nil {
		return rep, err
	}
	disk := list.Files
	if sub != "" {
		for i := range disk {
			disk[i].RelPath = filepath.Join(sub, disk[i].RelPath)
		}
		for i := range list.Unreadable {
			list.Unreadable[i] = filepath.Join(sub, list.Unreadable[i])
		}
	}
	rep.Unreadable = len(list.Unreadable)
	storedRows, err := s.App.FilesInRoot(ctx, root.ID)
	if err != nil {
		return rep, err
	}
	var stored []FileStat
	byPath := map[string]store.LibraryFile{}
	var missing []store.LibraryFile // recorded as missing anywhere in the root: maybe moved here
	for _, f := range storedRows {
		if f.Status == "missing" {
			missing = append(missing, f)
		}
		if sub != "" && !strings.HasPrefix(f.RelPath, sub+string(filepath.Separator)) && f.RelPath != sub {
			continue
		}
		if f.Status == "missing" {
			byPath[f.RelPath] = f
			continue // a missing file that came back counts as added
		}
		stored = append(stored, FileStat{RelPath: f.RelPath, Size: f.Size, MTime: f.MTime, Inode: f.Inode})
		byPath[f.RelPath] = f
	}
	d := Compare(disk, stored)
	// Files of folders that could not be read are not removed: they are just not seen now.
	d.Removed = slices.DeleteFunc(d.Removed, func(f FileStat) bool { return list.Covers(f.RelPath) })
	rep.Unchanged = d.Unchanged
	touched := map[int64]bool{}
	flush := func() {
		if s.Changed == nil || len(touched) == 0 || ctx.Err() != nil {
			return
		}
		ids := make([]int64, 0, len(touched))
		for id := range touched {
			ids = append(ids, id)
		}
		s.Changed(ctx, ids)
		touched = map[int64]bool{}
	}
	defer flush() // also when the scan stops early: what it recorded is handed on
	inARow := 0
	// failed counts a file that could not be recorded; too many in a row stop the scan.
	failed := func(path string, e error) error {
		rep.Failed++
		inARow++
		s.Log.Warn("scan: file not recorded, tried again next time", "path", path, "err", e)
		if inARow >= maxFailedInARow {
			return fmt.Errorf("%d files in a row could not be recorded: %w", inARow, e)
		}
		return nil
	}

	// Moved files: same size and partial hash as a removed (or missing) one keep their entity.
	removedBySize := map[int64][]store.LibraryFile{}
	for _, r := range d.Removed {
		removedBySize[r.Size] = append(removedBySize[r.Size], byPath[r.RelPath])
	}
	for _, m := range missing {
		removedBySize[m.Size] = append(removedBySize[m.Size], m)
	}
	cache := map[string]int64{} // top folder → entity id
	sc := &scanCache{episodes: map[int64][]core.Entity{}}
	todo := append(d.Added, d.Changed...)
	if maxItems > 0 {
		todo = limitItems(todo, h, maxItems, &rep)
	}
	setTotal(len(todo))
	for _, f := range todo {
		// Paused over the limits, slowed near them (each file is read, looked up, recorded).
		if err := s.Guard.Throttle(ctx); err != nil {
			return rep, err
		}
		step()
		if len(touched) >= changedBatch {
			flush()
		}
		abs := filepath.Join(root.Path, f.RelPath)
		old, known := byPath[f.RelPath]
		// A file recorded with its item (matched, or missing and back) keeps it: the item may
		// have been picked by hand, and tags edited or a file restored say nothing new about it.
		if known && old.EntityID > 0 && (old.Status == "matched" || old.Status == "missing") {
			phash, _ := PartialHash(abs)
			fid, err := s.App.UpsertFile(ctx, store.LibraryFile{RootID: root.ID, RelPath: f.RelPath, Size: f.Size, MTime: f.MTime,
				Inode: f.Inode, PHash: phash, EntityID: old.EntityID, Quality: old.Quality, Status: "matched"})
			if err != nil {
				if err := failed(abs, err); err != nil {
					return rep, err
				}
				continue
			}
			inARow = 0
			if old.Status == "missing" {
				rep.Added++
			} else {
				rep.Changed++
				_ = s.App.SetFileProbe(ctx, fid, "", "") // new contents: probed again
			}
			s.touch(ctx, touched, old.EntityID)
			continue
		}
		phash, _ := PartialHash(abs)
		if cands := removedBySize[f.Size]; len(cands) > 0 {
			moved := false
			for i, old := range cands {
				if old.PHash != "" && old.PHash == phash && old.RelPath != f.RelPath {
					_ = s.App.DeleteFile(ctx, old.ID)
					_, err := s.App.UpsertFile(ctx, store.LibraryFile{RootID: root.ID, RelPath: f.RelPath, Size: f.Size, MTime: f.MTime,
						Inode: f.Inode, PHash: phash, EntityID: old.EntityID, Quality: old.Quality, Probe: old.Probe, Status: movedStatus(old)})
					if err != nil {
						if err := failed(abs, err); err != nil {
							return rep, err
						}
						moved = true // not handled now: tried again next time
						break
					}
					inARow = 0
					removedBySize[f.Size] = append(cands[:i], cands[i+1:]...)
					markRemoved(&d, old.RelPath)
					if old.EntityID > 0 {
						s.touch(ctx, touched, old.EntityID)
					}
					rep.Moved++
					moved = true
					break
				}
			}
			if moved {
				continue
			}
		}
		if !known {
			// Imported by a download while this scan ran: the import recorded it already.
			if now, err := s.App.FileByPath(ctx, root.ID, f.RelPath); err == nil && now.Status == "matched" {
				rep.Unchanged++
				continue
			}
		}
		if known && old.Status != "missing" {
			rep.Changed++
		} else {
			rep.Added++
		}
		lf := store.LibraryFile{RootID: root.ID, RelPath: f.RelPath, Size: f.Size, MTime: f.MTime, Inode: f.Inode, PHash: phash}
		ids, topID, q, err := s.identify(ctx, root, h, f.RelPath, cache, sc, &rep)
		if err != nil {
			s.Log.Debug("unmapped", "path", abs, "err", err)
			lf.Status = "unmapped"
			rep.Unmapped++
		} else {
			lf.EntityID, lf.Quality, lf.Status = ids[0], q, "matched"
			touched[topID] = true
		}
		fid, err := s.App.UpsertFile(ctx, lf)
		if err != nil {
			if err := failed(abs, err); err != nil {
				return rep, err
			}
			continue
		}
		inARow = 0
		if len(ids) > 1 {
			for _, extra := range ids[1:] {
				if err := s.App.LinkFile(ctx, fid, extra); err != nil {
					s.Log.Warn("scan: episode not linked to its file", "path", abs, "err", err)
				}
			}
		}
	}
	for _, r := range d.Removed {
		old := byPath[r.RelPath]
		if _, err := os.Lstat(filepath.Join(root.Path, r.RelPath)); err == nil {
			// Still there but no longer a file of this kind (a sample, a booklet): not missing,
			// just not counted.
			if err := s.App.DeleteFile(ctx, old.ID); err != nil {
				if err := failed(r.RelPath, err); err != nil {
					return rep, err
				}
			}
			continue
		}
		if err := s.App.SetFileStatus(ctx, old.ID, "missing", old.EntityID); err != nil {
			if err := failed(r.RelPath, err); err != nil {
				return rep, err
			}
			continue
		}
		rep.Removed++
		if old.EntityID > 0 {
			s.touch(ctx, touched, old.EntityID)
		}
	}
	rep.Duration = time.Since(start)
	flush()
	if s.Probe != nil {
		go s.probeRoot(context.WithoutCancel(ctx), root)
	}
	s.Log.Info("scan finished", "report", rep.String())
	return rep, nil
}

// scanCache keeps what a scan reads more than once: the episodes of each series (a series of
// a thousand files would read its thousand episodes for each of them).
type scanCache struct {
	episodes map[int64][]core.Entity
}

// limitItems keeps the files of the first maxItems items (top folders, in path order) of
// todo, and counts the others in rep as left for the next scan.
func limitItems(todo []FileStat, h core.MediaHandler, maxItems int, rep *Report) []FileStat {
	sort.SliceStable(todo, func(i, j int) bool { return todo[i].RelPath < todo[j].RelPath })
	depth := core.FolderDepth(h)
	kept := map[string]bool{}
	left := map[string]bool{}
	out := todo[:0:0]
	for _, f := range todo {
		folder := media.TopFolder(f.RelPath, depth)
		if !kept[folder] && len(kept) >= maxItems {
			left[folder] = true
			rep.Left++
			continue
		}
		kept[folder] = true
		out = append(out, f)
	}
	rep.LeftItems = len(left)
	return out
}

// touch records the top-level entity of an entity as changed.
func (s *Scanner) touch(ctx context.Context, touched map[int64]bool, id int64) {
	if e, err := s.App.Entity(ctx, id); err == nil {
		if e.ParentID > 0 {
			touched[e.ParentID] = true
		} else {
			touched[e.ID] = true
		}
	}
}

// movedStatus is the status of a file found under a new path: a missing one is matched again
// when it has its item.
func movedStatus(old store.LibraryFile) string {
	if old.Status == "missing" {
		if old.EntityID > 0 {
			return "matched"
		}
		return "unmapped"
	}
	return old.Status
}

// markRemoved drops a path from the removed list (it was a move).
func markRemoved(d *Diff, rel string) {
	for i, r := range d.Removed {
		if r.RelPath == rel {
			d.Removed = append(d.Removed[:i], d.Removed[i+1:]...)
			return
		}
	}
}

// identify finds (or creates) the entities a file belongs to (several for multi-episode files).
func (s *Scanner) identify(ctx context.Context, root store.RootFolder, h core.MediaHandler, rel string,
	cache map[string]int64, sc *scanCache, rep *Report) (ids []int64, topID int64, quality string, err error) {
	pp, ok := h.(core.PathParser)
	if !ok {
		return nil, 0, "", fmt.Errorf("%s does not recognise library files", root.Kind)
	}
	if !h.MediaFile(rel, 1<<40) {
		return nil, 0, "", fmt.Errorf("not a %s file", root.Kind)
	}
	p, ok := pp.ParsePath(rel)
	folder := media.TopFolder(rel, core.FolderDepth(h))
	key := folder
	// A pattern of the administrator's: its folders say the title, year, author...
	if pm, isPM := h.(core.PathMatcher); isPM {
		if mp, f, k, matched := pm.MatchPath(rel); matched {
			p, folder, key, ok = mp, f, k, true
		}
	}
	if !ok {
		return nil, 0, "", fmt.Errorf("cannot parse %s", rel)
	}
	top, seen := cache[key]
	if !seen {
		e, created, err := s.resolveTop(ctx, root, folder, p)
		if err != nil {
			return nil, 0, "", err
		}
		top = e.ID
		cache[key] = top
		if created {
			rep.NewEntities++
		}
	}
	if root.Kind != core.KindTV {
		return []int64{top}, top, p.Quality, nil
	}
	eps := p.Episodes
	if len(eps) == 0 {
		eps = []int{p.Episode}
	}
	for _, n := range eps {
		pe := p
		pe.Episode = n
		id, err := s.episode(ctx, top, pe, sc)
		if err != nil {
			return nil, 0, "", err
		}
		ids = append(ids, id)
	}
	return ids, top, p.Quality, nil
}

// resolveTop finds the top-level entity of a folder: by provider id tag, by title and year,
// through the metadata providers, or creates it from the folder name.
func (s *Scanner) resolveTop(ctx context.Context, root store.RootFolder, folder string, p core.Parsed) (core.Entity, bool, error) {
	prov, id, hasTag := media.ParseIDTag(folder)
	if hasTag {
		if e, err := s.App.EntityByProviderID(ctx, root.Kind, prov, id); err == nil {
			return e, false, nil
		}
	}
	norm := textnorm.Title(p.Title)
	creator := func(e core.Entity) bool { // same artist/author when both are known
		for _, k := range []struct{ have, want string }{{e.Extra["artist"], p.Artist}, {e.Extra["author"], p.Author}} {
			if k.have != "" && k.want != "" && !media.SameName(k.have, k.want) {
				return false
			}
		}
		return true
	}
	if ents, err := s.App.Entities(ctx, store.EntityFilter{Kind: root.Kind, ParentID: -1, TitleNorm: []string{norm}}); err == nil {
		for _, e := range ents {
			if media.YearClose(e.Year, p.Year) && creator(e) {
				return e, false, nil
			}
		}
	}
	var ent *core.Entity
	if s.Meta != nil && s.Meta.Available(root.Kind) {
		if hasTag && prov == "tmdb" {
			ent, _ = s.Meta.Get(ctx, root.Kind, id)
		}
		if ent == nil {
			text := p.Title
			if who := p.Artist + p.Author; who != "" {
				text = who + " - " + p.Title
			}
			res, err := s.Meta.Lookup(ctx, core.Query{Kind: root.Kind, Text: text, Year: p.Year, Platform: p.Platform})
			if r, ok := media.Identify(res, p); err == nil && ok {
				if k := catalog.Key(r); k != "" {
					ent, _ = s.Meta.Get(ctx, root.Kind, catalog.GetID(k))
				}
				if ent == nil {
					ent = &r
				}
			}
		}
		// The provider id may already be in the library under another folder.
		if ent != nil {
			for pk, pv := range ent.IDs {
				if e, err := s.App.EntityByProviderID(ctx, root.Kind, pk, pv); err == nil {
					return e, false, nil
				}
			}
		}
	}
	if ent == nil {
		ent = &core.Entity{Title: p.Title, Year: p.Year, IDs: map[string]string{}, Extra: map[string]string{}}
		if hasTag {
			ent.IDs[prov] = id
		}
		if p.Artist != "" {
			ent.Extra["artist"] = p.Artist
		}
		if p.Author != "" {
			ent.Extra["author"] = p.Author
		}
	}
	if p.Platform != "" { // games: the platform folder it was found in
		if ent.Extra == nil {
			ent.Extra = map[string]string{}
		}
		ent.Extra["platform"] = p.Platform
	}
	ent.Kind, ent.RootID, ent.Path, ent.Monitored = root.Kind, root.ID, folder, s.monitorNew()
	eid, err := s.App.SaveEntity(ctx, *ent)
	if err != nil {
		return core.Entity{}, false, err
	}
	for _, ch := range ent.Children {
		ch.Kind, ch.ParentID = root.Kind, eid
		if _, err := s.App.SaveEntity(ctx, ch); err != nil {
			return core.Entity{}, false, err
		}
	}
	_ = s.App.AddHistory(ctx, eid, "added", ent.Title, map[string]string{"by": "library scan", "folder": folder})
	ent.ID = eid
	return *ent, true, nil
}

// episode returns (or creates) the child of a series for a parsed file.
func (s *Scanner) episode(ctx context.Context, seriesID int64, p core.Parsed, sc *scanCache) (int64, error) {
	if p.Season == 0 && p.Episode == 0 && p.Absolute == 0 && p.AirDate == "" {
		return 0, fmt.Errorf("no episode number")
	}
	kids, ok := sc.episodes[seriesID]
	if !ok {
		var err error
		if kids, err = s.App.Entities(ctx, store.EntityFilter{ParentID: seriesID}); err != nil {
			return 0, err
		}
		sc.episodes[seriesID] = kids
	}
	for _, k := range kids {
		switch {
		case p.AirDate != "" && k.Extra["air_date"] == p.AirDate:
			return k.ID, nil
		case p.Absolute > 0 && p.Season == 0 && k.Extra["absolute"] == strconv.Itoa(p.Absolute):
			return k.ID, nil
		case p.Episode > 0 && k.Season == p.Season && k.Episode == p.Episode:
			return k.ID, nil
		}
	}
	if p.Episode == 0 {
		return 0, fmt.Errorf("episode not found in the series")
	}
	// Unknown episode (no metadata): create it.
	ep := core.Entity{Kind: core.KindTV, ParentID: seriesID, Season: p.Season, Episode: p.Episode,
		Monitored: s.monitorNew(), Extra: map[string]string{}}
	id, err := s.App.SaveEntity(ctx, ep)
	if err == nil {
		ep.ID = id
		sc.episodes[seriesID] = append(kids, ep)
	}
	return id, err
}

// ProbeFailed is the probe summary stored for a file ffprobe could not read.
const ProbeFailed = "unreadable"

// probeRoot runs ffprobe on matched files that have not been probed yet.
func (s *Scanner) probeRoot(ctx context.Context, root store.RootFolder) {
	files, err := s.App.FilesInRoot(ctx, root.ID)
	if err != nil {
		return
	}
	todo := files[:0:0]
	for _, f := range files {
		if f.Status == "matched" && f.Probe == "" {
			todo = append(todo, f)
		}
	}
	if len(todo) == 0 {
		return
	}
	setTotal, step, end := s.track(root, true)
	defer end()
	setTotal(len(todo))
	for _, f := range todo {
		if s.Guard.Throttle(ctx) != nil {
			return
		}
		step()
		summary, real, err := s.Probe.Probe(ctx, filepath.Join(root.Path, f.RelPath), f.Quality)
		if err != nil || summary == "" {
			// Recorded, so an unreadable file is not read again after every scan.
			summary, real = ProbeFailed, ""
		}
		_ = s.App.SetFileProbe(ctx, f.ID, summary, real)
	}
}
