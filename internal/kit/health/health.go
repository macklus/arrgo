// Package health runs periodic checks (folders, clients, sources, media servers, metadata,
// ffprobe, solver, backups, disk space), shows them in the web and notifies new problems.
package health

import (
	"context"
	"fmt"
	"github.com/macklus/arrgo/internal/kit/schedule"
	"log/slog"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/kit/events"
	"github.com/macklus/arrgo/internal/store"
)

// Levels of a check.
const (
	OK    = "ok"
	Warn  = "warning"
	Error = "error"
)

// Check is one result.
type Check struct {
	Name    string `json:"name"`
	Level   string `json:"level"`
	Message string `json:"message"`
}

// SourceStatus is the part of indexer.Status the checks need.
type SourceStatus struct {
	Name      string
	Failures  int
	LastError string
}

// Tester checks a component.
type Tester interface {
	Test(ctx context.Context) error
}

// Checker gathers everything the checks need through small functions, so it does not
// depend on the packages that provide them.
type Checker struct {
	App          store.App
	Sources      func() []SourceStatus
	Clients      func() []core.Downloader
	MediaServers func() []core.MediaServer
	MetadataOK   func(kind core.MediaKind) bool
	// Telegram reports the account state when Telegram sources are enabled (nil = none).
	Telegram     func(ctx context.Context) (needed bool, account string, err error)
	FFprobe      bool
	SolverURL    string
	ConfigDir    string
	MinFreeBytes int64
	Announce     func(ctx context.Context, e core.Event)
	Events       *events.Hub
	Log          *slog.Logger

	mu   sync.Mutex
	last []Check
	at   time.Time
}

// Last returns the latest results and when they ran.
func (c *Checker) Last() ([]Check, time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]Check(nil), c.last...), c.at
}

// Problems returns the latest non-ok results.
func (c *Checker) Problems() []Check {
	var out []Check
	last, _ := c.Last()
	for _, ch := range last {
		if ch.Level != OK {
			out = append(out, ch)
		}
	}
	return out
}

func freeBytes(path string) int64 {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return -1
	}
	return int64(st.Bavail) * int64(st.Bsize)
}

// Run executes every check now.
func (c *Checker) Run(ctx context.Context) []Check {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	var out []Check
	add := func(name, level, msg string) { out = append(out, Check{Name: name, Level: level, Message: msg}) }
	minFree := c.MinFreeBytes
	if minFree == 0 {
		minFree = 5 << 30
	}

	roots, _ := c.App.RootFolders(ctx, "")
	if len(roots) == 0 {
		add("Root folders", Warn, "No root folders: nothing can be imported.")
	}
	kinds := map[core.MediaKind]bool{}
	for _, r := range roots {
		kinds[r.Kind] = true
		name := "Root folder " + r.Path
		if err := r.CanWrite(); err != nil {
			add(name, Error, "Not writable: "+err.Error())
			continue
		}
		if free := r.FreeBytes(); free >= 0 && free < minFree {
			add(name, Warn, fmt.Sprintf("Only %d MiB free.", free>>20))
			continue
		}
		add(name, OK, "Writable.")
	}

	if c.Clients != nil {
		clients := c.Clients()
		if len(clients) == 0 {
			add("Download clients", Warn, "No download client is enabled.")
		}
		for _, cl := range clients {
			t, ok := cl.(Tester)
			if !ok {
				continue
			}
			if err := t.Test(ctx); err != nil {
				add("Download client "+cl.Name(), Error, err.Error())
			} else {
				add("Download client "+cl.Name(), OK, "Reachable.")
			}
		}
	}
	if c.Sources != nil {
		srcs := c.Sources()
		if len(srcs) == 0 {
			add("Sources", Warn, "No source is enabled: nothing will be found.")
		}
		for _, s := range srcs {
			switch {
			case s.Failures >= 3:
				add("Source "+s.Name, Error, fmt.Sprintf("%d failed polls in a row: %s", s.Failures, s.LastError))
			case s.Failures > 0:
				add("Source "+s.Name, Warn, s.LastError)
			default:
				add("Source "+s.Name, OK, "Polling.")
			}
		}
	}
	if c.MediaServers != nil {
		for _, ms := range c.MediaServers() {
			t, ok := ms.(Tester)
			if !ok {
				continue
			}
			if err := t.Test(ctx); err != nil {
				add("Media server "+ms.Name(), Warn, err.Error())
			} else {
				add("Media server "+ms.Name(), OK, "Reachable.")
			}
		}
	}
	if c.MetadataOK != nil {
		for k := range kinds {
			if !c.MetadataOK(k) {
				add("Metadata for "+string(k), Warn, "No metadata provider: items can only be added by hand. Connect a metadata provider in Settings → Metadata providers.")
			}
		}
	}
	if c.Telegram != nil {
		if needed, account, err := c.Telegram(ctx); needed {
			if err != nil {
				add("Telegram account", Error, "Telegram channels are configured but the account is not usable: "+err.Error())
			} else {
				add("Telegram account", OK, "Logged in as "+account+".")
			}
		}
	}
	if !c.FFprobe {
		add("ffprobe", Warn, "ffprobe is not installed: real qualities are not verified.")
	}
	if c.SolverURL != "" {
		if u, err := url.Parse(c.SolverURL); err == nil {
			host := u.Host
			if !strings.Contains(host, ":") {
				host += ":80"
			}
			if conn, err := (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, "tcp", host); err != nil {
				add("Challenge solver", Warn, "Cannot reach "+c.SolverURL+": Cloudflare-protected indexers will fail.")
			} else {
				conn.Close()
				add("Challenge solver", OK, "Reachable.")
			}
		}
	}
	if c.ConfigDir != "" {
		if free := freeBytes(c.ConfigDir); free >= 0 && free < 1<<30 {
			add("Config volume", Warn, fmt.Sprintf("Only %d MiB free in %s.", free>>20, c.ConfigDir))
		}
		backups, _ := filepath.Glob(filepath.Join(c.ConfigDir, "backups", "app-*.db"))
		sort.Strings(backups)
		switch {
		case len(backups) == 0:
			add("Backups", Warn, "No backup of app.db yet (one is written every day, or use Settings → Backups).")
		default:
			if fi, err := os.Stat(backups[len(backups)-1]); err == nil && time.Since(fi.ModTime()) > 49*time.Hour {
				add("Backups", Warn, "The newest backup is older than two days.")
			} else {
				add("Backups", OK, "Recent backup: "+filepath.Base(backups[len(backups)-1]))
			}
		}
	}

	c.mu.Lock()
	prev := map[string]string{}
	for _, ch := range c.last {
		prev[ch.Name] = ch.Level
	}
	c.last, c.at = out, time.Now()
	c.mu.Unlock()
	for _, ch := range out {
		if ch.Level != OK && prev[ch.Name] != ch.Level {
			if c.Log != nil {
				c.Log.Warn("health", "check", ch.Name, "level", ch.Level, "message", ch.Message)
			}
			if c.Announce != nil {
				c.Announce(ctx, core.Event{Type: core.EventHealth, Title: "Health: " + ch.Name, Message: ch.Message})
			}
		}
	}
	c.Events.Publish(events.TopicHealth, out)
	return out
}

// Loop runs the checks once shortly after start, then on the aligned background cycle, at
// the same moment as the sources are read: no separate wake-up of the disks.
func (c *Checker) Loop(ctx context.Context, every time.Duration) {
	t := time.NewTimer(30 * time.Second)
	select {
	case <-ctx.Done():
		t.Stop()
		return
	case <-t.C:
		c.Run(ctx)
	}
	schedule.Every(ctx, every, func(ctx context.Context) { c.Run(ctx) })
}
