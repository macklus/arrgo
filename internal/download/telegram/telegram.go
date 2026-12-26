// Package telegram downloads tg:// references (documents of Telegram channels) natively,
// multi-part and resumable.
package telegram

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/download"
	tg "github.com/macklus/arrgo/internal/telegram"
)

// Downloader downloads tg:// references (one or more messages) natively over MTProto into
// /data/downloads/telegram/<channel>_<first message>/. Partial files resume after a restart.
type Downloader struct {
	Peers tg.Picker // the account that reads each channel
	Dir   string
	Log   *slog.Logger

	mu   sync.Mutex
	jobs map[string]*tgJob
}

type tgJob struct {
	total, done int64
	err         error
	finished    bool
	cancel      context.CancelFunc
}

var _ core.Downloader = (*Downloader)(nil)

func (d *Downloader) Name() string { return "telegram" }

// Handles tg:// references.
func (d *Downloader) Handles(ref core.SourceRef) bool {
	return download.Scheme(ref) == download.SchemeTelegram
}

// Add starts the download; the client reference is the folder name.
func (d *Downloader) Add(ctx context.Context, r core.Release) (string, error) {
	ch, ids, err := tg.ParseMessageRef(string(r.Ref))
	if err != nil {
		return "", err
	}
	if _, err := d.Peers.ForChannel(ctx, ch).API.Self(ctx); err != nil {
		return "", err
	}
	id := fmt.Sprintf("%d_%d", ch, ids[0])
	dir := filepath.Join(d.Dir, id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(dir, ".ref"), []byte(r.Ref), 0o644); err != nil {
		return "", err
	}
	d.start(id, string(r.Ref))
	return id, nil
}

func (d *Downloader) start(id, ref string) *tgJob {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.jobs == nil {
		d.jobs = map[string]*tgJob{}
	}
	if j, ok := d.jobs[id]; ok && j.err == nil {
		return j
	}
	ctx, cancel := context.WithCancel(context.Background())
	j := &tgJob{cancel: cancel}
	d.jobs[id] = j
	go d.run(ctx, id, ref, j)
	return j
}

func (d *Downloader) setErr(j *tgJob, err error) {
	d.mu.Lock()
	j.err = err
	d.mu.Unlock()
	if d.Log != nil {
		d.Log.Warn("telegram download failed", "err", err)
	}
}

func (d *Downloader) run(ctx context.Context, id, ref string, j *tgJob) {
	chID, ids, err := tg.ParseMessageRef(ref)
	if err != nil {
		d.setErr(j, err)
		return
	}
	peers := d.Peers.ForChannel(ctx, chID)
	ch, err := peers.ByID(ctx, chID)
	if err != nil {
		d.setErr(j, err)
		return
	}
	msgs, err := peers.API.Messages(ctx, ch, ids)
	if err != nil {
		d.setErr(j, tg.WrapFlood(err))
		return
	}
	if len(msgs) != len(ids) {
		d.setErr(j, fmt.Errorf("%d of %d messages are gone from the channel", len(ids)-len(msgs), len(ids)))
		return
	}
	var total int64
	for _, m := range msgs {
		if m.File == nil {
			d.setErr(j, fmt.Errorf("message %d has no file", m.ID))
			return
		}
		total += m.File.Size
	}
	d.mu.Lock()
	j.total = total
	d.mu.Unlock()
	dir := filepath.Join(d.Dir, id)
	var base int64
	for _, m := range msgs {
		name := download.SafeFileName(m.File.Name)
		if name == "" {
			name = "message-" + strconv.Itoa(m.ID) + ".bin"
		}
		final := filepath.Join(dir, name)
		if fi, err := os.Stat(final); err == nil && fi.Size() == m.File.Size {
			base += m.File.Size
			continue
		}
		part := final + ".part"
		var have int64
		if fi, err := os.Stat(part); err == nil {
			have = fi.Size()
		}
		for attempt := 0; ; attempt++ {
			err = peers.API.Download(ctx, ch, m.ID, part, have, func(done int64) {
				d.mu.Lock()
				j.done = base + done
				d.mu.Unlock()
			})
			var fw *tg.FloodWaitError
			if err != nil && errors.As(err, &fw) && attempt < 10 {
				select {
				case <-ctx.Done():
					return
				case <-time.After(fw.Wait):
				}
				if fi, serr := os.Stat(part); serr == nil {
					have = fi.Size()
				}
				continue
			}
			break
		}
		if err != nil {
			if ctx.Err() == nil {
				d.setErr(j, err)
			}
			return
		}
		if err := os.Rename(part, final); err != nil {
			d.setErr(j, err)
			return
		}
		base += m.File.Size
	}
	_ = os.WriteFile(filepath.Join(dir, ".done"), nil, 0o644)
	d.mu.Lock()
	j.finished, j.done = true, total
	d.mu.Unlock()
}

// Status reports progress; downloads unknown to this process resume from their folder.
func (d *Downloader) Status(ctx context.Context, id string) (core.Progress, error) {
	dir := filepath.Join(d.Dir, id)
	d.mu.Lock()
	j, ok := d.jobs[id]
	d.mu.Unlock()
	if !ok {
		if _, err := os.Stat(filepath.Join(dir, ".done")); err == nil {
			return core.Progress{Done: true, Percent: 100, Path: dir}, nil
		}
		ref, err := os.ReadFile(filepath.Join(dir, ".ref"))
		if err != nil {
			return core.Progress{}, fmt.Errorf("telegram download %s: %w", id, core.ErrNotFound)
		}
		j = d.start(id, strings.TrimSpace(string(ref)))
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	p := core.Progress{Path: dir, Done: j.finished}
	switch {
	case j.err != nil:
		p.Failed, p.Message = true, j.err.Error()
	case j.finished:
		p.Percent = 100
	case j.total > 0:
		p.Percent = float64(j.done) * 100 / float64(j.total)
	}
	return p, nil
}

// Remove cancels a download and deletes its folder when asked.
func (d *Downloader) Remove(ctx context.Context, id string, deleteData bool) error {
	d.mu.Lock()
	if j, ok := d.jobs[id]; ok {
		j.cancel()
		delete(d.jobs, id)
	}
	d.mu.Unlock()
	if deleteData {
		return os.RemoveAll(filepath.Join(d.Dir, id))
	}
	return nil
}

// MoveOnImport: nothing seeds the file, so arrgo deletes the download once it is imported.
func (d *Downloader) MoveOnImport() bool { return true }
