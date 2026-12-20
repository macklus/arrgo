package library

import (
	"context"
	"github.com/macklus/arrgo/internal/kit/schedule"
	"io/fs"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
)

// Run scans every root folder every interval (0 = never), aligned to the background cycle.
// It does not scan at start: reading a whole library (and probing its videos) is heavy on a
// NAS, so the library is scanned only when asked (the setup's folders step when asked, Scan all root folders), each
// import updates its own folder, and with watch, changes seen by fsnotify trigger a scan of
// the changed top folder after a quiet period (not for NFS/SMB).
func (s *Scanner) Run(ctx context.Context, interval time.Duration, watch bool) {
	if watch {
		go s.watch(ctx, 30*time.Second)
	}
	schedule.Every(ctx, interval, func(ctx context.Context) { s.ScanAll(ctx) })
}

func (s *Scanner) watch(ctx context.Context, quiet time.Duration) {
	w, err := fsnotify.NewWatcher()
	if err != nil {
		s.Log.Warn("file watching disabled", "err", err)
		return
	}
	defer w.Close()
	roots, err := s.App.RootFolders(ctx, "")
	if err != nil {
		return
	}
	add := func(dir string) {
		_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
			if err != nil || !d.IsDir() {
				return nil
			}
			if strings.HasPrefix(d.Name(), ".") && p != dir {
				return filepath.SkipDir
			}
			_ = w.Add(p)
			return nil
		})
	}
	for _, r := range roots {
		add(r.Path)
	}
	var mu sync.Mutex
	pending := map[string]*time.Timer{}
	for {
		select {
		case <-ctx.Done():
			return
		case err := <-w.Errors:
			s.Log.Warn("file watcher", "err", err)
		case ev, ok := <-w.Events:
			if !ok {
				return
			}
			if ev.Has(fsnotify.Create) {
				add(ev.Name) // new folders need their own watch
			}
			dir := filepath.Dir(ev.Name)
			mu.Lock()
			if t, ok := pending[dir]; ok {
				t.Reset(quiet)
			} else {
				pending[dir] = time.AfterFunc(quiet, func() {
					mu.Lock()
					delete(pending, dir)
					mu.Unlock()
					if err := s.ScanPath(ctx, dir); err != nil {
						s.Log.Debug("watch scan", "dir", dir, "err", err)
					}
				})
			}
			mu.Unlock()
		}
	}
}
