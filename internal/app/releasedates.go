package app

import (
	"context"
	"errors"
	"sync/atomic"
	"time"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/store"
)

// RefreshCalendar fetches what the calendar may still miss: new episodes of every series and
// the release dates of movies. One run at a time; a second call while it runs does nothing.
func (a *App) RefreshCalendar(ctx context.Context) {
	if !a.calendarRefreshing.CompareAndSwap(false, true) {
		return
	}
	defer a.calendarRefreshing.Store(false)
	a.Log.Info("calendar refresh started")
	a.refreshReleaseDates(ctx)
	if a.Engine != nil {
		a.Engine.RefreshAll(ctx)
	}
	a.Log.Info("calendar refresh finished")
}

// calendarRefreshingFlag is set while RefreshCalendar runs.
type calendarRefreshingFlag = atomic.Bool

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
		rd, err := a.TMDB.ReleaseDates(ctx, id)
		var ra *core.RetryAfterError
		if errors.As(err, &ra) {
			time.Sleep(ra.After)
			rd, err = a.TMDB.ReleaseDates(ctx, id)
		}
		if err != nil {
			a.Log.Debug("release dates", "title", m.Title, "err", err)
			continue
		}
		if enc := rd.Encode(); enc != "" && enc != m.Extra[core.ExtraReleaseDates] {
			if m.Extra == nil {
				m.Extra = map[string]string{}
			}
			m.Extra[core.ExtraReleaseDates] = enc
			if _, err := a.Repo.SaveEntity(ctx, m); err == nil {
				updated++
			}
		}
		time.Sleep(releaseDatesPause)
	}
	if updated > 0 {
		a.Log.Info("release dates updated", "movies", updated)
	}
}
