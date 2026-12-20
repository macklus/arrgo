// Package direct downloads plain http(s) files with resume (Range requests). Each download
// lives in its own folder under /data/downloads/http with a ".url" file, so it can resume
// after a restart.
package direct

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/download"
	"github.com/macklus/arrgo/internal/kit/fetch"
)

// Client is the direct HTTP downloader.
type Client struct {
	Dir   string       // /data/downloads/http
	Fetch core.Fetcher // Cloudflare-aware fetcher; nil = net/http
	Log   *slog.Logger

	mu   sync.Mutex
	jobs map[string]*job
}

type job struct {
	total, done int64
	failed      error
	finished    bool
	path        string
	cancel      context.CancelFunc
}

var _ core.Downloader = (*Client)(nil)

func (c *Client) Name() string { return "http" }

// Handles plain http(s) references.
func (c *Client) Handles(ref core.SourceRef) bool { return download.Scheme(ref) == download.SchemeHTTP }

func refID(ref string) string {
	h := sha1.Sum([]byte(ref))
	return hex.EncodeToString(h[:8])
}

// Add starts the download in the background. The client reference is a folder name.
func (c *Client) Add(ctx context.Context, r core.Release) (string, error) {
	id := refID(string(r.Ref))
	dir := filepath.Join(c.Dir, id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(dir, ".url"), []byte(string(r.Ref)), 0o644); err != nil {
		return "", err
	}
	c.start(id, string(r.Ref))
	return id, nil
}

func (c *Client) start(id, ref string) *job {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.jobs == nil {
		c.jobs = map[string]*job{}
	}
	if j, ok := c.jobs[id]; ok && !(j.failed != nil) {
		return j
	}
	ctx, cancel := context.WithCancel(context.Background())
	j := &job{cancel: cancel}
	c.jobs[id] = j
	go c.run(ctx, id, ref, j)
	return j
}

func (c *Client) do(ctx context.Context, req *http.Request) (*http.Response, error) {
	if c.Fetch != nil {
		return c.Fetch.Do(ctx, req)
	}
	return (&http.Client{}).Do(req.WithContext(ctx))
}

// fileName picks the name from Content-Disposition or the URL path.
func fileName(resp *http.Response, ref string) string {
	if _, params, err := mime.ParseMediaType(resp.Header.Get("Content-Disposition")); err == nil && params["filename"] != "" {
		return filepath.Base(params["filename"])
	}
	if u, err := url.Parse(ref); err == nil {
		if b := path.Base(u.Path); b != "/" && b != "." && b != "" {
			if dec, err := url.PathUnescape(b); err == nil {
				return dec
			}
			return b
		}
	}
	return "download.bin"
}

func (c *Client) run(ctx context.Context, id, ref string, j *job) {
	dir := filepath.Join(c.Dir, id)
	fail := func(err error) {
		c.mu.Lock()
		j.failed = err
		c.mu.Unlock()
		if c.Log != nil {
			c.Log.Warn("direct download failed", "url", fetch.Redact(ref), "err", err)
		}
	}
	// Resume: a ".part" file and its final name may exist from before.
	name, _ := os.ReadFile(filepath.Join(dir, ".name"))
	part := filepath.Join(dir, ".part")
	var have int64
	if fi, err := os.Stat(part); err == nil {
		have = fi.Size()
	}
	for attempt := 0; attempt < 5; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, ref, nil)
		if err != nil {
			fail(err)
			return
		}
		if have > 0 {
			req.Header.Set("Range", "bytes="+strconv.FormatInt(have, 10)+"-")
		}
		resp, err := c.do(ctx, req)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			time.Sleep(time.Duration(attempt+1) * 2 * time.Second)
			continue
		}
		if len(name) == 0 {
			name = []byte(fileName(resp, ref))
			_ = os.WriteFile(filepath.Join(dir, ".name"), name, 0o644)
		}
		flags := os.O_CREATE | os.O_WRONLY
		switch {
		case resp.StatusCode == http.StatusPartialContent:
			flags |= os.O_APPEND
		case resp.StatusCode == http.StatusOK:
			flags |= os.O_TRUNC
			have = 0
		case resp.StatusCode == http.StatusRequestedRangeNotSatisfiable && have > 0:
			resp.Body.Close()
			c.finish(j, dir, part, string(name))
			return
		default:
			resp.Body.Close()
			fail(fmt.Errorf("HTTP %d", resp.StatusCode))
			return
		}
		total := have + resp.ContentLength
		if resp.ContentLength < 0 {
			total = -1
		}
		c.mu.Lock()
		j.total, j.done = total, have
		c.mu.Unlock()
		f, err := os.OpenFile(part, flags, 0o644)
		if err != nil {
			resp.Body.Close()
			fail(err)
			return
		}
		n, err := io.Copy(f, &counter{r: resp.Body, add: func(n int) {
			c.mu.Lock()
			j.done += int64(n)
			c.mu.Unlock()
		}})
		resp.Body.Close()
		f.Close()
		have += n
		if err == nil {
			c.finish(j, dir, part, string(name))
			return
		}
		if ctx.Err() != nil {
			return
		}
	}
	fail(errors.New("too many interrupted attempts"))
}

func (c *Client) finish(j *job, dir, part, name string) {
	final := filepath.Join(dir, filepath.Base(name))
	if err := os.Rename(part, final); err != nil {
		c.mu.Lock()
		j.failed = err
		c.mu.Unlock()
		return
	}
	_ = os.WriteFile(filepath.Join(dir, ".done"), nil, 0o644)
	c.mu.Lock()
	j.finished, j.path = true, final
	c.mu.Unlock()
}

type counter struct {
	r   io.Reader
	add func(int)
}

func (c *counter) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	if n > 0 {
		c.add(n)
	}
	return n, err
}

// Status reports progress; unknown downloads are resumed from their folder.
func (c *Client) Status(ctx context.Context, id string) (core.Progress, error) {
	dir := filepath.Join(c.Dir, id)
	c.mu.Lock()
	j, ok := c.jobs[id]
	c.mu.Unlock()
	if !ok {
		if _, err := os.Stat(filepath.Join(dir, ".done")); err == nil {
			name, _ := os.ReadFile(filepath.Join(dir, ".name"))
			return core.Progress{Done: true, Percent: 100, Path: filepath.Join(dir, string(name))}, nil
		}
		ref, err := os.ReadFile(filepath.Join(dir, ".url"))
		if err != nil {
			return core.Progress{}, fmt.Errorf("download %s: %w", id, core.ErrNotFound)
		}
		j = c.start(id, strings.TrimSpace(string(ref)))
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	p := core.Progress{Path: j.path, Done: j.finished}
	switch {
	case j.failed != nil:
		p.Failed, p.Message = true, j.failed.Error()
	case j.finished:
		p.Percent = 100
	case j.total > 0:
		p.Percent = float64(j.done) * 100 / float64(j.total)
	}
	return p, nil
}

// Remove cancels a download and deletes its folder when asked.
func (c *Client) Remove(ctx context.Context, id string, deleteData bool) error {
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
