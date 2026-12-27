package engine

import (
	"context"
	"errors"
	"time"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/kit/schedule"
	"github.com/macklus/arrgo/internal/kit/textnorm"
	"github.com/macklus/arrgo/internal/store"
)

// Run tracks downloads and runs the backlog search.
//
// It only ticks (every tick) while something is in progress: a download, a post-processing
// or a search. When nothing is, it sleeps until the earliest delayed search is due or Wake is
// called (a grab, a failure), so an idle instance does not read the database at all. The
// backlog search (every backlog) and the seeding cleanup (every cycle) run aligned to the
// clock with the rest of the background work, not at start.
func (e *Engine) Run(ctx context.Context, tick, backlog time.Duration) {
	e.mu.Lock()
	if e.wake == nil {
		e.wake = make(chan struct{}, 1)
	}
	wake := e.wake
	e.mu.Unlock()
	go schedule.Every(ctx, schedule.Cycle, e.CleanupSeeded)
	go schedule.Every(ctx, backlog, e.Backlog)
	for {
		active, next := e.Tick(ctx) // the first one resumes work left by a restart
		var timer <-chan time.Time
		switch {
		case active:
			timer = time.After(tick)
		case !next.IsZero():
			timer = time.After(max(time.Until(next), time.Second))
		}
		select {
		case <-ctx.Done():
			return
		case <-wake:
		case <-timer: // nil when idle with nothing delayed: only Wake or the end
		}
	}
}

// newDownloadGrace is how long a just grabbed download may be unknown to its client.
const newDownloadGrace = 2 * time.Minute

// Wake makes the tracking loop look at the jobs now (after a grab, a failure, a delay).
func (e *Engine) Wake() {
	e.mu.Lock()
	if e.wake == nil {
		e.wake = make(chan struct{}, 1)
	}
	w := e.wake
	e.mu.Unlock()
	select {
	case w <- struct{}{}:
	default:
	}
}

// Tick tracks downloads, processes finished ones and retries delayed searches. It reports
// whether something is still in progress, and when the earliest delayed search is due.
func (e *Engine) Tick(ctx context.Context) (active bool, next time.Time) {
	jobs, err := e.App.Jobs(ctx, 0, core.StateWanted, core.StateSearching, core.StateGrabbed, core.StateDownloading,
		core.StateDownloaded, core.StateVerifying, core.StateUnpacking, core.StateImporting)
	if err != nil {
		e.Log.Error("load jobs", "err", err)
		return true, time.Time{}
	}
	for i := range jobs {
		j := &jobs[i]
		switch j.State {
		case core.StateWanted:
			if j.WaitUntil.IsZero() {
				continue
			}
			if !e.now().Before(j.WaitUntil) {
				go e.searchLater(j.ID)
				active = true
			} else if next.IsZero() || j.WaitUntil.Before(next) {
				next = j.WaitUntil
			}
		case core.StateSearching:
			active = true
			// A search interrupted by a restart: back to wanted.
			if !e.isBusy(j.ID) && e.now().Sub(j.UpdatedAt) > 10*time.Minute {
				j.State = core.StateWanted
				_ = e.App.SaveJob(ctx, j)
			}
		case core.StateGrabbed, core.StateDownloading:
			active = true
			e.track(ctx, j)
		default: // downloaded, verifying, unpacking, importing
			active = true
			if j.State == core.StateDownloaded && e.now().Before(j.WaitUntil) {
				// An import that failed on this machine: tried again later.
				if next.IsZero() || j.WaitUntil.Before(next) {
					next = j.WaitUntil
				}
				continue
			}
			if e.claim(j.ID) {
				go func(j store.JobRow) {
					defer e.release(j.ID)
					e.process(context.WithoutCancel(ctx), &j)
				}(*j)
			}
		}
	}
	return active, next
}

func (e *Engine) isBusy(id int64) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.busy[id]
}

func (e *Engine) searchLater(id int64) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	j, err := e.App.Job(ctx, id)
	if err != nil || j.State != core.StateWanted {
		return
	}
	if err := e.searchJob(ctx, &j, false); err != nil {
		e.Log.Warn("delayed search failed", "job_id", id, "err", err)
	}
}

// track updates one downloading job from its client.
func (e *Engine) track(ctx context.Context, j *store.JobRow) {
	if e.isBusy(j.ID) || e.Router == nil {
		return
	}
	c, err := e.Router().ByName(j.Client)
	if err != nil {
		e.Fail(ctx, j, "download client "+j.Client+" is gone", false)
		return
	}
	p, err := c.Status(ctx, j.ClientRef)
	if errors.Is(err, core.ErrNotFound) {
		// Clients may register a new download a moment after accepting it (qBittorrent adds
		// torrents asynchronously): only a download missing for a while is gone.
		if j.Progress == 0 && e.now().Sub(j.ProgressAt) < newDownloadGrace {
			return
		}
		e.Fail(ctx, j, "the download disappeared from "+j.Client, true)
		return
	}
	if err != nil {
		e.Log.Warn("download status", "job_id", j.ID, "client", j.Client, "err", err)
		return
	}
	prev := j.State
	if j.State == core.StateGrabbed {
		_ = j.Move(core.StateDownloading)
	}
	if p.Failed {
		e.Fail(ctx, j, "download failed: "+p.Message, true)
		return
	}
	changed := j.State != prev || p.Percent != j.Progress
	if msg := waitMessage(p); msg != j.Error {
		j.Error, changed = msg, true
	}
	if p.Percent > j.Progress+0.01 || j.ProgressAt.IsZero() {
		j.ProgressAt = e.now()
	}
	j.Progress = p.Percent
	if p.Done {
		j.Path = p.Path
		j.Progress = 100
		if err := j.Move(core.StateDownloaded); err != nil {
			e.Log.Error("job state", "job_id", j.ID, "err", err)
			return
		}
		_ = e.App.SaveJob(ctx, j)
		e.publish(j, j.Release.Title)
		if e.claim(j.ID) {
			go func(j store.JobRow) {
				defer e.release(j.ID)
				e.process(context.WithoutCancel(ctx), &j)
			}(*j)
		}
		return
	}
	if p.Waiting {
		// Waiting on purpose is not a stall: the clock restarts (saved every few minutes).
		if e.now().Sub(j.ProgressAt) > 5*time.Minute {
			j.ProgressAt, changed = e.now(), true
		}
	} else if e.StalledAfter > 0 && e.now().Sub(j.ProgressAt) > e.StalledAfter {
		e.Fail(ctx, j, "stalled: no progress for "+e.StalledAfter.String(), true)
		return
	}
	if !changed {
		return // no write while a download is paused or waiting for peers
	}
	_ = e.App.SaveJob(ctx, j)
	e.publish(j, j.Release.Title)
}

// CleanupSeeded removes imported torrents whose seeding goals are met, never before the
// minimum seeding of their source, and the torrents of failed jobs kept for that minimum.
func (e *Engine) CleanupSeeded(ctx context.Context) {
	if e.Router == nil {
		return
	}
	e.releaseHolds(ctx)
	if e.RemoveAfterSeeding == nil || !e.RemoveAfterSeeding() {
		return
	}
	jobs, err := e.App.Jobs(ctx, 200, core.StateImported)
	if err != nil {
		return
	}
	for i := range jobs {
		j := &jobs[i]
		if j.ClientRef == "" {
			continue
		}
		c, err := e.Router().ByName(j.Client)
		if err != nil {
			continue
		}
		p, err := c.Status(ctx, j.ClientRef)
		if errors.Is(err, core.ErrNotFound) {
			j.ClientRef = ""
			_ = e.App.SaveJob(ctx, j)
			continue
		}
		if err != nil || !p.SeedDone {
			continue
		}
		if days := e.seedMinimum(ctx, j.Release); !seededEnough(p, days) {
			continue // the tracker's minimum is not reached yet (paused by hand, or a shorter limit)
		}
		if err := c.Remove(ctx, j.ClientRef, true); err != nil {
			e.Log.Warn("remove seeded torrent", "job_id", j.ID, "err", err)
			continue
		}
		e.Log.Info("seeding finished, download removed", "job_id", j.ID, "release", j.Release.Title)
		j.ClientRef = ""
		_ = e.App.SaveJob(ctx, j)
	}
}

// RSSSync looks for wanted entities matching freshly indexed items and searches them
// (locally: the new items are already in the index).
func (e *Engine) RSSSync(ctx context.Context, items []store.IndexedItem) {
	byKind := map[core.MediaKind]map[string]bool{}
	for _, it := range items {
		k := it.Parsed.Kind
		if k == "" || it.Parsed.Title == "" {
			continue
		}
		if byKind[k] == nil {
			byKind[k] = map[string]bool{}
		}
		byKind[k][textnorm.Title(it.Parsed.Title)] = true
	}
	for kind, titles := range byKind {
		list := make([]string, 0, len(titles))
		for t := range titles {
			list = append(list, t)
		}
		ents, err := e.App.Entities(ctx, store.EntityFilter{Kind: kind, ParentID: -1, TitleNorm: list})
		if err != nil {
			continue
		}
		for _, ent := range ents {
			if !ent.Monitored {
				continue
			}
			if err := e.SearchEntity(ctx, ent.ID, false); err != nil {
				e.Log.Debug("rss sync search", "entity_id", ent.ID, "err", err)
			}
		}
	}
}

// Backlog creates jobs for monitored entities that need a download and searches them
// actively, one by one to be gentle with the indexers.
func (e *Engine) Backlog(ctx context.Context) {
	mon := true
	ents, err := e.App.Entities(ctx, store.EntityFilter{ParentID: -1, Monitored: &mon})
	if err != nil {
		e.Log.Error("backlog", "err", err)
		return
	}
	for _, ent := range ents {
		if ctx.Err() != nil {
			return
		}
		if err := e.SearchEntity(ctx, ent.ID, true); err != nil {
			e.Log.Debug("backlog search", "entity_id", ent.ID, "err", err)
		}
	}
}

// sourceSeedDays is the minimum seeding (days) of a source; 0 for usenet and when none is set.
func (e *Engine) sourceSeedDays(ctx context.Context, sourceID int64) int {
	if sourceID == 0 {
		return 0
	}
	c, err := e.App.Component(ctx, store.TableSources, sourceID)
	if err != nil || c.Bool("usenet") || c.Type == "newznab" {
		return 0
	}
	return max(0, c.Int("seed_days", 0))
}

// seedMinimum is the minimum seeding of a grabbed release: what its source asked when it was
// grabbed, or now if that is longer.
func (e *Engine) seedMinimum(ctx context.Context, r core.Release) int {
	return max(r.MinSeedDays, e.sourceSeedDays(ctx, r.SourceID))
}

// seededEnough reports whether a download has seeded days (unknown seeding time: no).
func seededEnough(p core.Progress, days int) bool {
	return days <= 0 || p.Seeding >= time.Duration(days)*24*time.Hour
}

// removeDownload removes the download of a failed or cancelled job from its client. A torrent
// that finished downloading and has not seeded its source's minimum stays: removing it would
// break the tracker's rules. It is kept (seed_holds) and removed by the cleanup later.
func (e *Engine) removeDownload(ctx context.Context, j *store.JobRow, why string) {
	if j.ClientRef == "" || e.Router == nil {
		return
	}
	c, err := e.Router().ByName(j.Client)
	if err != nil {
		return
	}
	if days := e.seedMinimum(ctx, j.Release); days > 0 {
		if p, err := c.Status(ctx, j.ClientRef); err == nil && p.Done && !seededEnough(p, days) {
			if err := e.App.HoldSeeding(ctx, store.SeedHold{Client: j.Client, ClientRef: j.ClientRef, Title: j.Release.Title, MinDays: days}); err == nil {
				e.Log.Info("download kept in the client for the source's minimum seeding", "job_id", j.ID, "release", j.Release.Title, "days", days, "why", why)
				return
			}
		}
	}
	if err := c.Remove(ctx, j.ClientRef, true); err != nil {
		e.Log.Warn("remove "+why+" download", "job_id", j.ID, "err", err)
	}
}

// releaseHolds removes the kept torrents that have seeded their minimum.
func (e *Engine) releaseHolds(ctx context.Context) {
	holds, err := e.App.SeedHolds(ctx)
	if err != nil {
		return
	}
	for _, h := range holds {
		c, err := e.Router().ByName(h.Client)
		if err != nil {
			continue
		}
		p, err := c.Status(ctx, h.ClientRef)
		if errors.Is(err, core.ErrNotFound) {
			_ = e.App.DropSeedHold(ctx, h.Client, h.ClientRef) // removed by hand
			continue
		}
		if err != nil || !seededEnough(p, h.MinDays) {
			continue
		}
		if err := c.Remove(ctx, h.ClientRef, true); err != nil {
			e.Log.Warn("remove kept torrent", "release", h.Title, "err", err)
			continue
		}
		_ = e.App.DropSeedHold(ctx, h.Client, h.ClientRef)
		e.Log.Info("minimum seeding reached, kept download removed", "release", h.Title, "days", h.MinDays)
	}
}

// waitMessage is what a downloading job shows: why its client holds it, or nothing.
func waitMessage(p core.Progress) string {
	if p.Waiting {
		return p.Message
	}
	return ""
}
