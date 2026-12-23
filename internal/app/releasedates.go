package app

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/store"
)

// calendarRun is the state of the calendar refresh, shown on the home page while it runs.
type calendarRun struct {
	mu          sync.Mutex
	running     bool
	label       string // what is refreshed ("December 2026")
	done, total int
}

// CalendarProgress reports the calendar refresh running now.
func (a *App) CalendarProgress() (label string, done, total int, running bool) {
	r := &a.calendarRun
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.label, r.done, r.total, r.running
}

// RefreshCalendar asks the providers again, skipping their cache, for what the calendar shows
// between from and to: the release dates of the movies with a date in those days (or none yet)
// and the episodes of the series airing then or still running. One run at a time; a call while
// one runs returns false.
func (a *App) RefreshCalendar(ctx context.Context, from, to time.Time, label string) bool {
	r := &a.calendarRun
	r.mu.Lock()
	if r.running {
		r.mu.Unlock()
		return false
	}
	r.running, r.label, r.done, r.total = true, label, 0, 0
	r.mu.Unlock()
	go func() {
		defer func() {
			r.mu.Lock()
			r.running = false
			r.mu.Unlock()
		}()
		a.refreshCalendar(core.Fresh(ctx), from, to, label)
	}()
	return true
}

func (a *App) refreshCalendar(ctx context.Context, from, to time.Time, label string) {
	lo, hi := from.Format("2006-01-02"), to.Format("2006-01-02")
	in := func(d string) bool { return d != "" && d >= lo && d <= hi }
	var movies []core.Entity
	if a.TMDB != nil && a.TMDB.Configured() {
		all, _ := a.Repo.Entities(ctx, store.EntityFilter{Kind: core.KindMovie, ParentID: -1})
		for _, m := range all {
			if m.IDs["tmdb"] == "" {
				continue
			}
			pick := m.Extra[core.ExtraReleaseDates] == "" || m.Extra["release_date"] == "" ||
				in(m.Extra["release_date"]) || in(m.Extra["digital_release"])
			for _, cr := range core.ParseReleaseDates(m.Extra[core.ExtraReleaseDates]) {
				pick = pick || in(cr.Theatrical) || in(cr.Digital) || in(cr.Physical)
			}
			if pick {
				movies = append(movies, m)
			}
		}
	}
	var series []int64
	if a.Engine != nil {
		all, _ := a.Repo.Entities(ctx, store.EntityFilter{Kind: core.KindTV, ParentID: -1})
		for _, sr := range all {
			pick := !strings.EqualFold(sr.Extra["status"], "Ended") && !strings.EqualFold(sr.Extra["status"], "Canceled")
			if !pick {
				eps, _ := a.Repo.Entities(ctx, store.EntityFilter{ParentID: sr.ID})
				for _, ep := range eps {
					if in(ep.Extra["air_date"]) {
						pick = true
						break
					}
				}
			}
			if pick {
				series = append(series, sr.ID)
			}
		}
	}
	r := &a.calendarRun
	r.mu.Lock()
	r.total = len(movies) + len(series)
	r.mu.Unlock()
	step := func() {
		r.mu.Lock()
		r.done++
		r.mu.Unlock()
	}
	a.Log.Info("calendar refresh started", "period", label, "movies", len(movies), "series", len(series))
	updated, added := 0, 0
	for _, m := range movies {
		if ctx.Err() != nil {
			return
		}
		if a.fetchReleaseDates(ctx, m) {
			updated++
		}
		step()
		time.Sleep(releaseDatesPause)
	}
	for _, id := range series {
		if ctx.Err() != nil {
			return
		}
		n, err := a.Engine.RefreshSeries(ctx, id)
		if err != nil {
			a.Log.Warn("calendar refresh: series", "entity_id", id, "err", err)
		}
		added += n
		step()
		time.Sleep(releaseDatesPause)
	}
	releases, err := a.fetchReleases(ctx, lo, hi, func(n int) {
		r.mu.Lock()
		r.total += n
		r.mu.Unlock()
	}, step)
	if err != nil {
		a.Log.Warn("calendar refresh: releases", "period", label, "err", err)
	}
	a.Log.Info("calendar refresh finished", "period", label, "movies_updated", updated, "episodes_added", added, "releases", releases)
}

// releaseDatesPause spaces the TMDB calls of the daily refresh.
var releaseDatesPause = 200 * time.Millisecond

// refreshReleaseDates fetches the release dates by country of the movies that can still have
// one ahead: those without them and those released in the last year or not yet. Older movies
// are left alone, so a big library costs one call per movie only once. TMDB answers are
// cached for a week.
func (a *App) refreshReleaseDates(ctx context.Context) {
	if a.TMDB == nil || !a.TMDB.Configured() {
		return
	}
	movies, err := a.Repo.Entities(ctx, store.EntityFilter{Kind: core.KindMovie, ParentID: -1})
	if err != nil {
		return
	}
	cutoff := time.Now().AddDate(-1, 0, 0).Format("2006-01-02")
	updated := 0
	for _, m := range movies {
		if ctx.Err() != nil {
			return
		}
		id := m.IDs["tmdb"]
		if id == "" {
			continue
		}
		if m.Extra[core.ExtraReleaseDates] != "" && m.Extra["release_date"] != "" && m.Extra["release_date"] < cutoff {
			continue
		}
		if a.fetchReleaseDates(ctx, m) {
			updated++
		}
		time.Sleep(releaseDatesPause)
	}
	if updated > 0 {
		a.Log.Info("release dates updated", "movies", updated)
	}
}

// fetchReleaseDates asks TMDB for the release dates of one movie and stores them when they
// changed. It reports whether they did.
func (a *App) fetchReleaseDates(ctx context.Context, m core.Entity) bool {
	id := m.IDs["tmdb"]
	rd, err := a.TMDB.ReleaseDates(ctx, id)
	var ra *core.RetryAfterError
	if errors.As(err, &ra) {
		time.Sleep(ra.After)
		rd, err = a.TMDB.ReleaseDates(ctx, id)
	}
	if err != nil {
		a.Log.Debug("release dates", "title", m.Title, "err", err)
		return false
	}
	enc := rd.Encode()
	if enc == "" || enc == m.Extra[core.ExtraReleaseDates] {
		return false
	}
	if m.Extra == nil {
		m.Extra = map[string]string{}
	}
	m.Extra[core.ExtraReleaseDates] = enc
	_, err = a.Repo.SaveEntity(ctx, m)
	return err == nil
}
