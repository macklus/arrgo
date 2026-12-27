package engine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/engine/nfo"
	"github.com/macklus/arrgo/internal/engine/pipeline"
	"github.com/macklus/arrgo/internal/engine/unpack"
	"github.com/macklus/arrgo/internal/kit/events"
	"github.com/macklus/arrgo/internal/library"
	"github.com/macklus/arrgo/internal/media"
	"github.com/macklus/arrgo/internal/store"
)

// stepFunc adapts a function to core.Step.
type stepFunc struct {
	name string
	fn   func(ctx context.Context, j *core.Job) error
}

func (s stepFunc) Name() string                               { return s.name }
func (s stepFunc) Run(ctx context.Context, j *core.Job) error { return s.fn(ctx, j) }

// process runs the post-processing pipeline of a finished download.
func (e *Engine) process(ctx context.Context, row *store.JobRow) {
	t, err := e.load(ctx, row.EntityID)
	if err != nil {
		e.Fail(ctx, row, "cannot load the entity: "+err.Error(), false)
		return
	}
	// Steps are idempotent: a job interrupted by a restart starts the pipeline again.
	if row.State != core.StateDownloaded {
		row.State = core.StateDownloaded
	}
	retrying := strings.HasPrefix(row.Error, "import failed")
	row.WaitUntil, row.Error = time.Time{}, ""
	var cleanup func()
	defer func() {
		if cleanup != nil {
			cleanup()
		}
	}()
	p := &pipeline.Pipeline{
		Steps: []pipeline.StepState{
			{State: core.StateVerifying, Step: stepFunc{"verify", func(ctx context.Context, j *core.Job) error { return e.verify(t, j) }}},
			{State: core.StateUnpacking, Step: stepFunc{"unpack", func(ctx context.Context, j *core.Job) error {
				var err error
				cleanup, err = e.unpack(ctx, t, j)
				return err
			}}},
			{State: core.StateImporting, Step: stepFunc{"import", func(ctx context.Context, j *core.Job) error { return e.importFiles(ctx, t, j) }}},
		},
		Save: func(ctx context.Context, j *core.Job) error {
			row.Job = *j
			e.publish(row, t.label())
			return e.App.SaveJob(ctx, row)
		},
	}
	job := row.Job
	if err := p.Run(ctx, &job); err != nil {
		row.Job = job
		if retryable(err) {
			e.retryImport(ctx, row, t, err, !retrying)
			return
		}
		e.Fail(ctx, row, err.Error(), true)
		return
	}
	row.Job = job
	e.removeImported(ctx, row)
	_ = e.App.SaveJob(ctx, row)
	e.Events.Publish(events.TopicLibrary, map[string]any{"entity_id": t.ent.ID, "action": "imported"})
}

// ImportRetry is how long a job whose import failed for a reason of this machine (disk full,
// permissions, a root folder not mounted) waits before the import is tried again.
const ImportRetry = 30 * time.Minute

// errNotHere marks import errors of this machine, not of the release.
type errNotHere struct{ error }

func (e errNotHere) Unwrap() error { return e.error }

// retryable reports errors a retry can fix once the machine is fixed: the download is kept
// and the release is not blocklisted.
func retryable(err error) bool {
	var nh errNotHere
	if errors.As(err, &nh) {
		return true
	}
	for _, en := range []error{syscall.ENOSPC, syscall.EDQUOT, syscall.EACCES, syscall.EPERM, syscall.EROFS,
		syscall.EIO, syscall.ENAMETOOLONG, syscall.EBUSY, syscall.ESTALE, syscall.ENOTCONN, syscall.EHOSTDOWN} {
		if errors.Is(err, en) {
			return true
		}
	}
	msg := strings.ToLower(err.Error()) // unpackers do not always wrap the system error
	for _, s := range []string{"no space left", "disk quota", "read-only file system", "permission denied", "input/output error"} {
		if strings.Contains(msg, s) {
			return true
		}
	}
	return false
}

// retryImport keeps a finished download whose import failed on this machine and tries again
// later; the queue shows why.
func (e *Engine) retryImport(ctx context.Context, row *store.JobRow, t target, err error, announce bool) {
	at := e.now().Add(ImportRetry)
	e.Log.Warn("import failed, trying again later", "job_id", row.ID, "release", row.Release.Title, "err", err, "at", at)
	row.State, row.WaitUntil = core.StateDownloaded, at
	row.Error = "import failed, trying again at " + at.Format("15:04") + ": " + err.Error()
	if announce { // once, not every retry
		e.announce(ctx, core.EventFailure, "Import failed: "+t.label(), row.Error)
	}
	_ = e.App.SaveJob(ctx, row)
	e.publish(row, t.label())
}

// removeImported deletes the finished download of a client nothing seeds from (direct links,
// Telegram, YouTube): the file is in the library now, so it is moved rather than copied.
// Torrents stay for seeding; usenet clients follow "Remove after seeding".
func (e *Engine) removeImported(ctx context.Context, row *store.JobRow) {
	if e.Router == nil || row.ClientRef == "" {
		return
	}
	c, err := e.Router().ByName(row.Client)
	if err != nil {
		return
	}
	if m, ok := c.(core.ImportMover); !ok || !m.MoveOnImport() {
		return
	}
	if err := c.Remove(ctx, row.ClientRef, true); err != nil {
		e.Log.Warn("remove imported download", "job_id", row.ID, "err", err)
		return
	}
	row.ClientRef = ""
}

// verify checks the download exists and lists its files (media files and archives).
func (e *Engine) verify(t target, j *core.Job) error {
	if j.Path == "" {
		return errors.New("the client did not report where the download is")
	}
	fi, err := os.Stat(j.Path)
	if err != nil {
		return fmt.Errorf("download not found at %s: %w", j.Path, err)
	}
	var files []string
	if !fi.IsDir() {
		files = []string{j.Path}
	} else {
		err = filepath.WalkDir(j.Path, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			files = append(files, p)
			return nil
		})
		if err != nil {
			return err
		}
	}
	var keep []string
	for _, f := range files {
		if unpack.Suspicious(f) {
			return fmt.Errorf("%w: %s", unpack.ErrSuspicious, filepath.Base(f))
		}
		// Regular files only: a symbolic link in a download could point anywhere (the
		// database, say) and would be copied into the library.
		info, err := os.Lstat(f)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		if t.handler.MediaFile(f, info.Size()) || unpack.IsArchive(f) || unpack.IsRawPart(f) {
			if info.Size() == 0 {
				if t.ent.Kind == core.KindGame {
					continue // game folders may hold empty files; they are not the game
				}
				return fmt.Errorf("empty file %s", filepath.Base(f))
			}
			keep = append(keep, f)
		}
	}
	if len(keep) == 0 {
		return errors.New("no media files in the download")
	}
	j.Files = keep
	return nil
}

// unpack extracts archives when the download has no media files of its own.
func (e *Engine) unpack(ctx context.Context, t target, j *core.Job) (func(), error) {
	var media, archives, pieces []string
	keeper, _ := t.handler.(core.ArchiveKeeper)
	for _, f := range j.Files {
		if unpack.IsRawPart(f) {
			pieces = append(pieces, f)
			continue
		}
		if unpack.IsArchive(f) && (keeper == nil || !keeper.KeepArchive(f)) {
			if unpack.FirstVolume(f) {
				archives = append(archives, f)
			}
			continue
		}
		media = append(media, f)
	}
	if len(pieces) > 0 && len(media) == 0 {
		// A video cut in byte pieces (Movie.mkv.001…): joined into a temporary folder.
		dir := filepath.Join(filepath.Dir(pieces[0]), ".arrgo-join")
		if e.DataDir != "" {
			dir = filepath.Join(e.DataDir, ".tmp", "join", strconv.FormatInt(j.ID, 10))
		}
		_ = os.RemoveAll(dir)
		cleanup := func() { _ = os.RemoveAll(dir) }
		joined, err := unpack.JoinParts(dir, pieces)
		if err != nil {
			return cleanup, err
		}
		for _, f := range joined {
			if info, err := os.Stat(f); err == nil && t.handler.MediaFile(f, info.Size()) {
				media = append(media, f)
			}
		}
		if len(media) == 0 {
			return cleanup, errors.New("no media files in the joined pieces")
		}
		j.Files = media
		return cleanup, nil
	}
	if len(archives) == 0 || len(media) > 0 {
		j.Files = media
		return nil, nil
	}
	if e.Unpack == nil {
		return nil, errors.New("the download is an archive and unpacking is not available")
	}
	files, cleanup, err := e.Unpack.Unpack(ctx, j.ID, archives)
	if err != nil {
		return cleanup, err
	}
	media = media[:0]
	for _, f := range files {
		if unpack.Suspicious(f) {
			return cleanup, fmt.Errorf("%w: %s", unpack.ErrSuspicious, filepath.Base(f))
		}
		if info, err := os.Stat(f); err == nil && t.handler.MediaFile(f, info.Size()) {
			media = append(media, f)
		}
	}
	if len(media) == 0 {
		return cleanup, errors.New("no media files inside the archives")
	}
	j.Files = media
	return cleanup, nil
}

// importFiles places the files in the library (hardlink or copy), records them and notifies.
func (e *Engine) importFiles(ctx context.Context, t target, j *core.Job) error {
	if fi, err := os.Stat(t.root.Path); err != nil || !fi.IsDir() {
		return errNotHere{fmt.Errorf("the root folder %s is not reachable (is its disk mounted?)", t.root.Path)}
	}
	if ents, err := os.ReadDir(t.root.Path); err == nil && len(ents) == 0 && e.App.CountFilesInRoot(ctx, t.root.ID) > 0 {
		return errNotHere{fmt.Errorf("the root folder %s is empty but has files recorded (is its disk mounted?)", t.root.Path)}
	}
	siblings := []core.Entity{}
	if t.parent != nil {
		siblings, _ = e.App.Entities(ctx, store.EntityFilter{ParentID: t.parent.ID})
	}
	q := j.Release.Parsed.Quality
	plan, err := t.handler.Plan(t.ent, t.parent, siblings, j.Files, q)
	if err != nil {
		return err
	}
	j.Imported = nil
	// Only placements the profile accepts: other episodes of a pack never downgrade.
	var keep []core.Placement
	for _, pl := range plan {
		if pl.EntityID != t.ent.ID && e.App.HasFile(ctx, pl.EntityID) {
			if ok, _ := t.profile.Accept(e.App.BestQuality(ctx, pl.EntityID), pl.Quality, false); !ok {
				continue
			}
		}
		keep = append(keep, pl)
	}
	old, upgraded, err := e.replaced(ctx, t, keep)
	if err != nil {
		return err
	}
	placed := map[string]int64{} // destination → library file id
	for _, pl := range keep {
		dst := filepath.Join(t.root.Path, pl.Rel)
		if fid, ok := placed[dst]; ok {
			// Multi-episode file: already imported for its first episode.
			if err := e.App.LinkFile(ctx, fid, pl.EntityID); err != nil {
				return err
			}
			e.closeWanted(ctx, pl.EntityID, j.ID)
			continue
		}
		fid, err := e.place(ctx, t, pl, dst, j.Release, upgraded[pl.EntityID])
		if err != nil {
			return err
		}
		placed[dst] = fid
		e.closeWanted(ctx, pl.EntityID, j.ID)
		j.Imported = append(j.Imported, dst)
	}
	// The new files are in place: only now the replaced ones go to the recycle bin.
	if err := e.recycleOld(ctx, old); err != nil {
		return err
	}
	// Remember the folder of a top-level entity created on first import.
	top := t.ent
	if t.parent != nil {
		top = *t.parent
	}
	if top.Path == "" && len(keep) > 0 {
		top.Path = media.TopFolder(keep[0].Rel, core.FolderDepth(t.handler))
		_, _ = e.App.SaveEntity(ctx, top)
	}
	if t.ent.Kind == core.KindGame {
		return nil // no .nfo and no media server for games
	}
	if e.WriteNFO != nil && e.WriteNFO() {
		e.writeNFO(ctx, t, keep)
	}
	if e.Media != nil {
		e.Media.Queue(j.Imported...)
	}
	return nil
}

// recycleOld moves replaced files to the recycle bin and forgets them.
func (e *Engine) recycleOld(ctx context.Context, old []oldFile) error {
	for _, f := range old {
		if err := e.recycle(f.path); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("recycle old file: %w", err)
		}
		_ = e.App.DeleteFile(ctx, f.id)
	}
	return nil
}

type oldFile struct {
	id   int64
	path string
}

// replaced lists the files of the entities being imported that the new placements replace
// (they go to the recycle bin once the new ones are in place), and which entities are upgraded.
func (e *Engine) replaced(ctx context.Context, t target, plan []core.Placement) ([]oldFile, map[int64]bool, error) {
	dsts := map[string]bool{}
	entities := map[int64]bool{}
	for _, pl := range plan {
		dsts[filepath.Join(t.root.Path, pl.Rel)] = true
		entities[pl.EntityID] = true
	}
	upgraded := map[int64]bool{}
	var out []oldFile
	for id := range entities {
		old, err := e.App.FilesForEntity(ctx, id)
		if err != nil {
			return nil, nil, err
		}
		for _, f := range old {
			if f.EntityID != id {
				continue // a child's or another episode's file
			}
			if (t.ent.Kind == core.KindMovie || t.ent.Kind == core.KindTV) && media.IsExtra(f.RelPath) {
				continue // a trailer or featurette next to the movie: not what the upgrade replaces
			}
			root, err := e.App.RootFolder(ctx, f.RootID)
			if err != nil {
				continue
			}
			oldPath := filepath.Join(root.Path, f.RelPath)
			if dsts[oldPath] {
				continue // the same destination: handled by place (resumed import or same name)
			}
			out = append(out, oldFile{id: f.ID, path: oldPath})
			upgraded[id] = true
		}
	}
	return out, upgraded, nil
}

// place imports one file: hardlinks (or copies) it, records it, probes it and writes history.
func (e *Engine) place(ctx context.Context, t target, pl core.Placement, dst string, rel core.Release, upgrade bool) (int64, error) {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return 0, fmt.Errorf("create %s: %w", filepath.Dir(dst), err)
	}
	if existing, err := e.App.FileByPath(ctx, t.root.ID, mustRel(t.root.Path, dst)); err == nil && !sameFile(dst, pl.Src) && existing.EntityID == pl.EntityID {
		upgrade = true
	}
	if !sameFile(dst, pl.Src) {
		// The new file is staged next to its destination first: a failed copy never leaves
		// the entity without its old file.
		tmp := dst + ".arrgo-new"
		if err := linkOrCopy(pl.Src, tmp); err != nil {
			return 0, fmt.Errorf("import %s: %w", filepath.Base(pl.Src), err)
		}
		if _, err := os.Lstat(dst); err == nil {
			if err := e.recycle(dst); err != nil {
				os.Remove(tmp)
				return 0, fmt.Errorf("recycle existing file: %w", err)
			}
		}
		if err := os.Rename(tmp, dst); err != nil {
			os.Remove(tmp)
			return 0, fmt.Errorf("import %s: %w", filepath.Base(pl.Src), err)
		}
	}
	info, err := os.Stat(dst)
	if err != nil {
		return 0, err
	}
	relPath, _ := filepath.Rel(t.root.Path, dst)
	lf := store.LibraryFile{RootID: t.root.ID, RelPath: relPath, Size: info.Size(), MTime: info.ModTime().Unix(),
		EntityID: pl.EntityID, Quality: pl.Quality, Status: "matched"}
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		lf.Inode = st.Ino
	}
	lf.PHash, _ = library.PartialHash(dst)
	fid, err := e.App.UpsertFile(ctx, lf)
	if err != nil {
		return 0, err
	}
	if e.Probe != nil && pl.Quality != "" {
		summary, real, err := e.Probe.Probe(ctx, dst, pl.Quality)
		switch {
		case err != nil:
			e.Log.Debug("probe failed", "path", dst, "err", err)
		case real != "" && real != pl.Quality:
			// The release lied about its quality: keep the file with its real quality and
			// blocklist the release so it is not grabbed again.
			_ = e.App.SetFileProbe(ctx, fid, summary, real)
			if rel.Title != "" {
				_ = e.App.Block(ctx, store.BlockEntry{SourceID: rel.SourceID, GUID: rel.GUID, Title: rel.Title,
					Reason: "quality mismatch: claimed " + pl.Quality + ", real " + real, EntityID: pl.EntityID})
			}
			_ = e.App.AddHistory(ctx, pl.EntityID, "quality_mismatch", filepath.Base(dst), map[string]string{"claimed": pl.Quality, "real": real})
			e.Log.Warn("quality mismatch", "path", dst, "claimed", pl.Quality, "real", real)
		default:
			_ = e.App.SetFileProbe(ctx, fid, summary, "")
		}
	}
	event, typ := "imported", core.EventImport
	if upgrade {
		event, typ = "upgraded", core.EventUpgrade
	}
	_ = e.App.AddHistory(ctx, pl.EntityID, event, filepath.Base(dst), map[string]string{"quality": pl.Quality, "path": dst})
	e.Log.Info(event, "entity_id", pl.EntityID, "path", dst)
	e.announce(ctx, typ, strings.ToUpper(event[:1])+event[1:]+" "+t.label(), filepath.Base(dst))
	return fid, nil
}

// closeWanted closes the wanted job of an entity whose file arrived with another job
// (episodes of a season pack).
func (e *Engine) closeWanted(ctx context.Context, entityID, byJob int64) {
	j, err := e.App.ActiveJob(ctx, entityID)
	if err != nil || j.ID == byJob || j.State != core.StateWanted {
		return
	}
	j.State, j.Error = core.StateImported, fmt.Sprintf("imported with job %d", byJob)
	_ = e.App.SaveJob(ctx, &j)
}

// recycle moves a file into /data/.recycle/<date>/ keeping its name.
func (e *Engine) recycle(path string) error {
	if e.DataDir == "" {
		return os.Remove(path)
	}
	dir := filepath.Join(e.DataDir, ".recycle", e.now().Format("2006-01-02"))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	dst := filepath.Join(dir, filepath.Base(path))
	if _, err := os.Lstat(dst); err == nil {
		dst = filepath.Join(dir, strconv.FormatInt(time.Now().UnixNano(), 36)+"-"+filepath.Base(path))
	}
	if err := os.Rename(path, dst); err != nil {
		if err := linkOrCopy(path, dst); err != nil {
			return err
		}
		return os.Remove(path)
	}
	return nil
}

func mustRel(base, p string) string {
	r, err := filepath.Rel(base, p)
	if err != nil {
		return p
	}
	return r
}

func sameFile(a, b string) bool {
	fa, err1 := os.Stat(a)
	fb, err2 := os.Stat(b)
	return err1 == nil && err2 == nil && os.SameFile(fa, fb)
}

// linkOrCopy hardlinks src to dst, or copies it when they are on different filesystems.
func linkOrCopy(src, dst string) error {
	os.Remove(dst) // a leftover of an interrupted import
	if err := os.Link(src, dst); err == nil {
		return nil
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := dst + ".arrgo-part"
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(tmp)
		return err
	}
	if err := out.Sync(); err != nil {
		out.Close()
		os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dst)
}

// writeNFO writes Kodi .nfo files for imported movies and episodes.
func (e *Engine) writeNFO(ctx context.Context, t target, plan []core.Placement) {
	for _, pl := range plan {
		dst := filepath.Join(t.root.Path, pl.Rel)
		var err error
		switch t.ent.Kind {
		case core.KindMovie:
			err = nfo.Movie(filepath.Dir(dst), t.ent)
		case core.KindTV:
			if t.parent == nil {
				continue
			}
			ep, gerr := e.App.Entity(ctx, pl.EntityID)
			if gerr != nil {
				continue
			}
			err = nfo.Episode(dst, *t.parent, ep)
			if err == nil {
				err = nfo.Show(filepath.Join(t.root.Path, media.TopFolder(pl.Rel, 1)), *t.parent)
			}
		}
		if err != nil {
			e.Log.Warn("write nfo", "path", dst, "err", err)
		}
	}
}

// Recycle moves a file to the recycle bin (deleting items with their files).
func (e *Engine) Recycle(path string) error { return e.recycle(path) }

// CleanRecycle removes the recycle bin folders older than days.
func (e *Engine) CleanRecycle(days int) (int, error) {
	if e.DataDir == "" || days <= 0 {
		return 0, nil
	}
	dir := filepath.Join(e.DataDir, ".recycle")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0, nil
	}
	cut := e.now().AddDate(0, 0, -days).Format("2006-01-02")
	n := 0
	for _, en := range entries {
		if en.IsDir() && len(en.Name()) == 10 && en.Name() < cut {
			if err := os.RemoveAll(filepath.Join(dir, en.Name())); err != nil {
				return n, err
			}
			n++
		}
	}
	return n, nil
}
