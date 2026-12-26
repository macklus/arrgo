// Package youtube downloads "ytdl+" references (YouTube videos and anything else yt-dlp
// supports) with yt-dlp, into /data/downloads/youtube/<id>. Interrupted downloads resume:
// yt-dlp keeps its partial files and is started again for the same folder.
package youtube

import (
	"bufio"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/download"
	"github.com/macklus/arrgo/internal/kit/load"
	"github.com/macklus/arrgo/internal/kit/ytdlp"
)

// Format is the yt-dlp format asked for: the best video and audio, merged (ffmpeg).
const Format = "bv*+ba/b"

// Client runs yt-dlp downloads.
type Client struct {
	Dir   string // /data/downloads/youtube
	Tools string
	Log   *slog.Logger
	// command replaces yt-dlp in tests.
	command func(ctx context.Context, bin string, args ...string) *exec.Cmd

	mu   sync.Mutex
	jobs map[string]*job
}

type job struct {
	percent  float64
	failed   error
	finished bool
	cancel   context.CancelFunc
}

var _ core.Downloader = (*Client)(nil)

func (c *Client) Name() string { return "youtube" }

// Handles "ytdl+" references.
func (c *Client) Handles(ref core.SourceRef) bool { return download.Scheme(ref) == download.SchemeYTDL }

func refID(ref string) string {
	h := sha1.Sum([]byte(ref))
	return hex.EncodeToString(h[:8])
}

// Add starts the download in the background. The client reference is a folder name.
func (c *Client) Add(_ context.Context, r core.Release) (string, error) {
	if _, err := ytdlp.Binary(c.Tools); err != nil && c.command == nil {
		return "", err
	}
	id := refID(string(r.Ref))
	dir := filepath.Join(c.Dir, id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(dir, ".url"), []byte(download.StripPrefix(r.Ref)), 0o644); err != nil {
		return "", err
	}
	c.start(id)
	return id, nil
}

func (c *Client) start(id string) *job {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.jobs == nil {
		c.jobs = map[string]*job{}
	}
	if j, ok := c.jobs[id]; ok && j.failed == nil {
		return j
	}
	ctx, cancel := context.WithCancel(context.Background())
	j := &job{cancel: cancel}
	c.jobs[id] = j
	go c.run(ctx, id, j)
	return j
}

func (c *Client) run(ctx context.Context, id string, j *job) {
	dir := filepath.Join(c.Dir, id)
	fail := func(err error) {
		c.mu.Lock()
		j.failed = err
		c.mu.Unlock()
		if c.Log != nil {
			c.Log.Warn("video download failed", "id", id, "err", err)
		}
	}
	u, err := os.ReadFile(filepath.Join(dir, ".url"))
	if err != nil {
		fail(err)
		return
	}
	bin, err := ytdlp.Binary(c.Tools)
	if err != nil && c.command == nil {
		fail(err)
		return
	}
	args := []string{"--newline", "--no-warnings", "--no-playlist", "--continue", "--format", Format,
		"--merge-output-format", "mkv", "--progress-template", "download:arrgo %(progress._percent_str)s",
		"--output", filepath.Join(dir, "%(title)s [%(id)s].%(ext)s"), "--", strings.TrimSpace(string(u))}
	run := exec.CommandContext
	if c.command != nil {
		run = c.command
	}
	cmd := run(ctx, bin, args...)
	out, err := cmd.StdoutPipe()
	if err != nil {
		fail(err)
		return
	}
	var stderr strings.Builder
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		fail(err)
		return
	}
	load.Lower(cmd.Process.Pid) // yt-dlp and the ffmpeg it runs to merge take what the machine has left
	readProgress(out, func(p float64) {
		c.mu.Lock()
		j.percent = p
		c.mu.Unlock()
	})
	if err := cmd.Wait(); err != nil {
		if ctx.Err() != nil {
			return // removed
		}
		msg := strings.TrimSpace(stderr.String())
		if i := strings.LastIndex(msg, "\n"); i >= 0 {
			msg = msg[i+1:]
		}
		fail(fmt.Errorf("yt-dlp: %w: %s", err, msg))
		return
	}
	_ = os.WriteFile(filepath.Join(dir, ".done"), nil, 0o644)
	c.mu.Lock()
	j.finished, j.percent = true, 100
	c.mu.Unlock()
}

// readProgress reads "arrgo  42.5%" lines (the progress template) from yt-dlp. A video with
// separate video and audio streams goes from 0 to 100 twice: shown as one 0-100 run.
func readProgress(r io.Reader, set func(float64)) {
	sc := bufio.NewScanner(r)
	part, last := 0, 0.0
	for sc.Scan() {
		rest, ok := strings.CutPrefix(strings.TrimSpace(sc.Text()), "arrgo")
		if !ok {
			continue
		}
		p, err := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(rest), "%"), 64)
		if err != nil {
			continue
		}
		if p+1 < last && part == 0 {
			part = 1 // the second stream started
		}
		last = p
		set(min((float64(part)*100+p)/2, 99))
	}
}

// Status reports progress; unknown downloads are resumed from their folder.
func (c *Client) Status(_ context.Context, id string) (core.Progress, error) {
	dir := filepath.Join(c.Dir, id)
	c.mu.Lock()
	j, ok := c.jobs[id]
	c.mu.Unlock()
	if !ok {
		if _, err := os.Stat(filepath.Join(dir, ".done")); err == nil {
			return core.Progress{Done: true, Percent: 100, Path: dir}, nil
		}
		if _, err := os.Stat(filepath.Join(dir, ".url")); err != nil {
			return core.Progress{}, fmt.Errorf("download %s: %w", id, core.ErrNotFound)
		}
		j = c.start(id)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	p := core.Progress{Percent: j.percent, Done: j.finished}
	if j.finished {
		p.Path = dir
	}
	if j.failed != nil {
		p.Failed, p.Message = true, j.failed.Error()
	}
	return p, nil
}

// Remove cancels a download and deletes its folder when asked.
func (c *Client) Remove(_ context.Context, id string, deleteData bool) error {
	c.mu.Lock()
	if j, ok := c.jobs[id]; ok {
		j.cancel()
		delete(c.jobs, id)
	}
	c.mu.Unlock()
	if deleteData {
		return os.RemoveAll(filepath.Join(c.Dir, id))
	}
	return nil
}

// Test checks that yt-dlp is installed.
func (c *Client) Test(context.Context) error {
	_, err := ytdlp.Binary(c.Tools)
	return err
}

// MoveOnImport: nothing seeds the file, so arrgo deletes the download once it is imported.
func (c *Client) MoveOnImport() bool { return true }
