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
// Network, disk and Telegram errors are retried with a growing pause (up to Backoff's last
// value) instead of failing: on Telegram the channel copy is often the only one. Only a
// message that is gone, or has no file, fails the download.
type Downloader struct {
	Peers tg.Picker // the account that reads each channel
	Dir   string
	Log   *slog.Logger
	// Max is how many downloads run at once (0 = 2): more only brings flood waits.
	Max int
	// Backoff are the pauses between retries; the last one repeats (nil = 30s … 15min).
	Backoff []time.Duration

	mu    sync.Mutex
	jobs  map[string]*tgJob
	slots chan struct{}
}

type tgJob struct {
	total, done int64
	err         error  // permanent failure
	wait        string // why it is held: queued or retrying
	finished    bool
	cancel      context.CancelFunc
}

var defaultBackoff = []time.Duration{30 * time.Second, time.Minute, 2 * time.Minute, 5 * time.Minute, 15 * time.Minute}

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
	if d.slots == nil {
		n := d.Max
		if n <= 0 {
			n = 2
		}
		d.slots = make(chan struct{}, n)
	}
	if j, ok := d.jobs[id]; ok && j.err == nil {
		return j
	}
	ctx, cancel := context.WithCancel(context.Background())
	j := &tgJob{cancel: cancel, wait: "waiting for another Telegram download to finish"}
	d.jobs[id] = j
	go d.run(ctx, id, ref, j)
	return j
}

func (d *Downloader) setErr(j *tgJob, err error) {
	d.mu.Lock()
	j.err, j.wait = err, ""
	d.mu.Unlock()
	if d.Log != nil {
		d.Log.Warn("telegram download failed", "err", err)
	}
}

func (d *Downloader) setWait(j *tgJob, why string) {
	d.mu.Lock()
	j.wait = why
	d.mu.Unlock()
}

// pause waits after a failed attempt; false when the download was cancelled meanwhile.
func (d *Downloader) pause(ctx context.Context, j *tgJob, attempt int, err error) bool {
	steps := d.Backoff
	if len(steps) == 0 {
		steps = defaultBackoff
	}
	wait := steps[min(attempt, len(steps)-1)]
	var fw *tg.FloodWaitError
	if errors.As(err, &fw) && fw.Wait > wait {
		wait = fw.Wait
	}
	d.setWait(j, fmt.Sprintf("retrying at %s: %v", time.Now().Add(wait).Format("15:04"), err))
	if d.Log != nil {
		d.Log.Warn("telegram download: retrying", "err", err, "in", wait)
	}
	select {
	case <-ctx.Done():
		return false
	case <-time.After(wait):
		return true
	}
}

// permanent reports errors no retry can fix: the message or its file is gone.
func permanent(err error) bool {
	return errors.Is(err, tg.ErrNoDocument) || errors.Is(err, errGone)
}

var errGone = errors.New("gone from the channel")

// prepare reads the messages of the download (again after each failure: file references
// expire and accounts reconnect).
func (d *Downloader) prepare(ctx context.Context, chID int64, ids []int) (*tg.Peers, tg.Channel, []tg.Message, error) {
	peers := d.Peers.ForChannel(ctx, chID)
	ch, err := peers.ByID(ctx, chID)
	if err != nil {
		return nil, ch, nil, err
	}
	msgs, err := peers.API.Messages(ctx, ch, ids)
	if err != nil {
		return nil, ch, nil, tg.WrapFlood(err)
	}
	if len(msgs) != len(ids) {
		return nil, ch, nil, fmt.Errorf("%d of %d messages are %w", len(ids)-len(msgs), len(ids), errGone)
	}
	for _, m := range msgs {
		if m.File == nil {
			return nil, ch, nil, fmt.Errorf("message %d: %w", m.ID, tg.ErrNoDocument)
		}
	}
	return peers, ch, msgs, nil
}

func (d *Downloader) run(ctx context.Context, id, ref string, j *tgJob) {
	chID, ids, err := tg.ParseMessageRef(ref)
	if err != nil {
		d.setErr(j, err)
		return
	}
	select {
	case d.slots <- struct{}{}:
	case <-ctx.Done():
		return
	}
	defer func() { <-d.slots }()
	d.setWait(j, "")
	dir := filepath.Join(d.Dir, id)
	for attempt := 0; ; attempt++ {
		err := d.attempt(ctx, dir, chID, ids, j)
		if err == nil || ctx.Err() != nil {
			return
		}
		if permanent(err) {
			d.setErr(j, err)
			return
		}
		if !d.pause(ctx, j, attempt, err) {
			return
		}
		d.setWait(j, "")
	}
}

// attempt downloads what is missing; files already complete are kept.
func (d *Downloader) attempt(ctx context.Context, dir string, chID int64, ids []int, j *tgJob) error {
	peers, ch, msgs, err := d.prepare(ctx, chID, ids)
	if err != nil {
		return err
	}
	var total int64
	for _, m := range msgs {
		total += m.File.Size
	}
	d.mu.Lock()
	j.total = total
	d.mu.Unlock()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	var base int64
	for _, m := range msgs {
		name := download.SafeFileName(tg.FileName(m))
		if name == "" {
			name = "message-" + strconv.Itoa(m.ID) + tg.ExtFor(m.File.MIME)
		}
		final := filepath.Join(dir, name)
		if fi, err := os.Stat(final); err == nil && fi.Size() == m.File.Size {
			base += m.File.Size
			continue
		}
		part := final + ".part"
		err := peers.API.Download(ctx, ch, m.ID, part, tg.ResumeOffset(part), func(done int64) {
			d.mu.Lock()
			j.done = base + done
			d.mu.Unlock()
		})
		if err != nil {
			return err
		}
		if err := os.Rename(part, final); err != nil {
			return err
		}
		tg.DropMark(part)
		base += m.File.Size
	}
	if err := os.WriteFile(filepath.Join(dir, ".done"), nil, 0o644); err != nil {
		return err
	}
	d.mu.Lock()
	j.finished, j.done = true, total
	d.mu.Unlock()
	return nil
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
	case j.wait != "":
		p.Waiting, p.Message = true, j.wait
		if j.total > 0 {
			p.Percent = float64(j.done) * 100 / float64(j.total)
		}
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
