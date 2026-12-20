package mediaserver

import (
	"context"
	"log/slog"
	"path/filepath"
	"sync"
	"time"

	"github.com/macklus/arrgo/internal/core"
)

// Batcher groups notifications: paths queued within Window are sent together, once per folder.
type Batcher struct {
	Servers func() []core.MediaServer
	Window  time.Duration
	Log     *slog.Logger

	mu      sync.Mutex
	pending map[string]bool
	timer   *time.Timer
}

// Queue adds paths; the folder of each file is what gets rescanned.
func (b *Batcher) Queue(paths ...string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.pending == nil {
		b.pending = map[string]bool{}
	}
	for _, p := range paths {
		b.pending[folderOf(p)] = true
	}
	if b.timer == nil {
		b.timer = time.AfterFunc(b.Window, func() { b.Flush(context.Background()) })
	}
}

func folderOf(p string) string {
	if filepath.Ext(p) != "" {
		return filepath.Dir(p)
	}
	return p
}

// Flush sends what is pending now. Errors are logged per server.
func (b *Batcher) Flush(ctx context.Context) {
	b.mu.Lock()
	paths := make([]string, 0, len(b.pending))
	for p := range b.pending {
		paths = append(paths, p)
	}
	b.pending = nil
	if b.timer != nil {
		b.timer.Stop()
		b.timer = nil
	}
	b.mu.Unlock()
	if len(paths) == 0 || b.Servers == nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	for _, s := range b.Servers() {
		if err := s.Notify(ctx, paths); err != nil {
			if b.Log != nil {
				b.Log.Warn("media server notify failed", "server", s.Name(), "err", err)
			}
			continue
		}
		if b.Log != nil {
			b.Log.Info("media server notified", "server", s.Name(), "paths", len(paths))
		}
	}
}
