// Package library scans the root folders and works out what is there, what is missing and what changed.
// Scanning never modifies files.
package library

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/macklus/arrgo/internal/media"
)

// FileStat is what library_files stores for the incremental diff.
type FileStat struct {
	RelPath string
	Size    int64
	MTime   int64
	Inode   uint64
}

// IsMedia reports whether the file is a video, audio or book file (any kind but games).
func IsMedia(name string) bool {
	ext := strings.ToLower(filepath.Ext(name))
	return media.VideoExt[ext] || media.AudioExt[ext] || media.BookExt[ext]
}

// Listing is what Walk found: the files it kept and the folders (relative) it could not read,
// whose recorded files must not be taken as removed.
type Listing struct {
	Files      []FileStat
	Unreadable []string
}

// Covers reports whether rel is inside a folder that could not be read.
func (l Listing) Covers(rel string) bool {
	for _, u := range l.Unreadable {
		if u == "" || rel == u || strings.HasPrefix(rel, u+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

// Walk goes through root and returns the files keep accepts (nil = IsMedia), stat only.
// Symbolic links to folders and files are followed (a library spread over disks); hidden
// folders and files are skipped. A root that does not exist or is not a folder is an error,
// so a disk that is not mounted is never taken as a library whose files were all deleted.
func Walk(ctx context.Context, root string, keep func(name string, size int64) bool) (Listing, error) {
	return WalkPaced(ctx, root, keep, nil)
}

// WalkPaced is Walk calling pace before each folder it reads (nil = never): listing a big
// library stats every file, which loads a NAS; pace pauses or slows it while the machine is
// busy (load.Guard.Throttle).
func WalkPaced(ctx context.Context, root string, keep func(name string, size int64) bool, pace func(context.Context) error) (Listing, error) {
	info, err := os.Stat(root)
	if err != nil {
		return Listing{}, fmt.Errorf("root folder %s is not reachable: %w", root, err)
	}
	if !info.IsDir() {
		return Listing{}, fmt.Errorf("root folder %s is not a folder", root)
	}
	if keep == nil {
		keep = func(name string, _ int64) bool { return IsMedia(name) }
	}
	w := walker{ctx: ctx, keep: keep, seen: map[string]bool{}, pace: pace}
	err = w.dir(root, "")
	return w.out, err
}

type walker struct {
	ctx  context.Context
	keep func(string, int64) bool
	seen map[string]bool // real paths of the folders walked (links may loop)
	out  Listing
	pace func(context.Context) error
}

func (w *walker) dir(abs, rel string) error {
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		if w.seen[real] {
			return nil
		}
		w.seen[real] = true
	}
	if w.pace != nil {
		if err := w.pace(w.ctx); err != nil {
			return err
		}
	}
	ents, err := os.ReadDir(abs)
	if err != nil {
		// Unreadable (permissions, a network share that hiccups): its files are kept as they are.
		w.out.Unreadable = append(w.out.Unreadable, rel)
		return nil
	}
	for _, d := range ents {
		if err := w.ctx.Err(); err != nil {
			return err
		}
		name := d.Name()
		if strings.HasPrefix(name, ".") {
			continue // .recycle, .tmp, .DS_Store...
		}
		p, r := filepath.Join(abs, name), filepath.Join(rel, name)
		var info fs.FileInfo
		if d.Type()&fs.ModeSymlink != 0 {
			if info, err = os.Stat(p); err != nil {
				// A link to a disk that is not there now: what was recorded under it stays.
				w.out.Unreadable = append(w.out.Unreadable, r)
				continue
			}
		} else if d.IsDir() {
			if err := w.dir(p, r); err != nil {
				return err
			}
			continue
		} else if info, err = d.Info(); err != nil {
			w.out.Unreadable = append(w.out.Unreadable, r)
			continue
		}
		if info.IsDir() {
			if err := w.dir(p, r); err != nil {
				return err
			}
			continue
		}
		if !info.Mode().IsRegular() || !w.keep(name, info.Size()) {
			continue
		}
		f := FileStat{RelPath: r, Size: info.Size(), MTime: info.ModTime().Unix()}
		if st, ok := info.Sys().(*syscall.Stat_t); ok {
			f.Inode = st.Ino
		}
		w.out.Files = append(w.out.Files, f)
	}
	return nil
}

// Diff compares what is on disk with what is stored.
type Diff struct {
	Added, Changed, Removed []FileStat
	Unchanged               int
}

// Compare computes the diff by relative path (different size or mtime = changed).
func Compare(disk, stored []FileStat) Diff {
	old := make(map[string]FileStat, len(stored))
	for _, f := range stored {
		old[f.RelPath] = f
	}
	var d Diff
	for _, f := range disk {
		o, ok := old[f.RelPath]
		switch {
		case !ok:
			d.Added = append(d.Added, f)
		case o.Size != f.Size || o.MTime != f.MTime:
			d.Changed = append(d.Changed, f)
		default:
			d.Unchanged++
		}
		delete(old, f.RelPath)
	}
	for _, f := range old {
		d.Removed = append(d.Removed, f)
	}
	return d
}
