package engine

import (
	"context"
	"errors"
	"time"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/store"
	"github.com/macklus/arrgo/internal/textnorm"
)

// Run ticks the engine every interval and runs the backlog search every backlog interval.
func (e *Engine) Run(ctx context.Context, tick, backlog time.Duration) {
	e.Tick(ctx) // resume work left by a restart
	t := time.NewTicker(tick)
	defer t.Stop()
	var bl <-chan time.Time
	if backlog > 0 {
		b := time.NewTicker(backlog)
		defer b.Stop()
		bl = b.C
		go e.Backlog(ctx)
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			e.Tick(ctx)
		case <-bl:
			go e.Backlog(ctx)
		}
	}
}

// Tick tracks downloads, processes finished ones and retries delayed searches.
func (e *Engine) Tick(ctx context.Context) {
	jobs, err := e.App.Jobs(ctx, 0, core.StateWanted, core.StateSearching, core.StateGrabbed, core.StateDownloading,
		core.StateDownloaded, core.StateVerifying, core.StateUnpacking, core.StateImporting)
	if err != nil {
		e.Log.Error("load jobs", "err", err)
		return
	}
	for i := range jobs {
		j := &jobs[i]
		switch j.State {
		case core.StateWanted:
			if !j.WaitUntil.IsZero() && !e.now().Before(j.WaitUntil) {
				go e.searchLater(j.ID)
			}
		case core.StateSearching:
			// A search interrupted by a restart: back to wanted.
			if !e.isBusy(j.ID) && e.now().Sub(j.UpdatedAt) > 10*time.Minute {
				j.State = core.StateWanted
				_ = e.App.SaveJob(ctx, j)
			}
		case core.StateGrabbed, core.StateDownloading:
			e.track(ctx, j)
		default: // downloaded, verifying, unpacking, importing
			if e.claim(j.ID) {
				go func(j store.JobRow) {
					defer e.release(j.ID)
					e.process(context.WithoutCancel(ctx), &j)
				}(*j)
			}
		}
	}
	e.cleanupSeeded(ctx)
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
		e.Fail(ctx, j, "the download disappeared from "+j.Client, true)
		return
	}
	if err != nil {
		e.Log.Warn("download status", "job_id", j.ID, "client", j.Client, "err", err)
		return
	}
	if j.State == core.StateGrabbed {
		_ = j.Move(core.StateDownloading)
	}
	if p.Failed {
		e.Fail(ctx, j, "download failed: "+p.Message, true)
		return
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
	if e.StalledAfter > 0 && e.now().Sub(j.ProgressAt) > e.StalledAfter {
		e.Fail(ctx, j, "stalled: no progress for "+e.StalledAfter.String(), true)
		return
	}
	_ = e.App.SaveJob(ctx, j)
	e.publish(j, j.Release.Title)
}

// cleanupSeeded removes imported torrents whose seeding goals are met.
func (e *Engine) cleanupSeeded(ctx context.Context) {
	if e.RemoveAfterSeeding == nil || !e.RemoveAfterSeeding() || e.Router == nil {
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
