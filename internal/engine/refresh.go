package engine

import (
	"context"
	"fmt"
	"time"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/store"
)

// MetaGetter loads an entity from the metadata providers (metadata.Chain).
type MetaGetter interface {
	Get(ctx context.Context, kind core.MediaKind, id string) (*core.Entity, error)
}

// refreshKey is the id a series is refreshed by: its TMDB id, else the id of the live
// provider it was added from ("tvmaze:82"), which the metadata chain routes to it.
func refreshKey(series core.Entity) string {
	if id := series.IDs["tmdb"]; id != "" {
		return id
	}
	for _, p := range []string{"tvmaze", "anilist", "mal", "anidb"} {
		if id := series.IDs[p]; id != "" {
			return p + ":" + id
		}
	}
	return ""
}

// RefreshSeries updates the episodes of a series from its provider: new episodes are added
// (monitored according to the series' monitor option) and titles and air dates are updated.
func (e *Engine) RefreshSeries(ctx context.Context, id int64) (added int, err error) {
	series, err := e.App.Entity(ctx, id)
	if err != nil {
		return 0, err
	}
	key := refreshKey(series)
	if series.Kind != core.KindTV || key == "" || e.Meta == nil {
		return 0, nil
	}
	fresh, err := e.Meta.Get(ctx, core.KindTV, key)
	if err != nil {
		return 0, fmt.Errorf("refresh %s: %w", series.Title, err)
	}
	kids, err := e.App.Entities(ctx, store.EntityFilter{ParentID: id})
	if err != nil {
		return 0, err
	}
	have := map[[2]int]core.Entity{}
	lastSeason := 0
	for _, k := range kids {
		have[[2]int{k.Season, k.Episode}] = k
	}
	for _, ch := range fresh.Children {
		lastSeason = max(lastSeason, ch.Season)
	}
	opt := series.Extra["monitor"]
	for _, ch := range fresh.Children {
		key := [2]int{ch.Season, ch.Episode}
		if old, ok := have[key]; ok {
			changed := old.Title != ch.Title || old.Extra["air_date"] != ch.Extra["air_date"]
			if changed {
				old.Title = ch.Title
				for k, v := range ch.Extra {
					old.Extra[k] = v
				}
				_, _ = e.App.SaveEntity(ctx, old)
			}
			continue
		}
		ch.Kind, ch.ParentID = core.KindTV, id
		switch opt {
		case "none", "first_season":
			ch.Monitored = false
		case "last_season":
			ch.Monitored = ch.Season == lastSeason
		default: // all, future, missing
			ch.Monitored = ch.Season > 0
		}
		if _, err := e.App.SaveEntity(ctx, ch); err != nil {
			return added, err
		}
		added++
	}
	if added > 0 {
		e.Log.Info("new episodes", "series", series.Title, "count", added)
		_ = e.EnsureJobs(ctx, id)
	}
	return added, nil
}

// RefreshAll refreshes every series, gently.
func (e *Engine) RefreshAll(ctx context.Context) {
	ents, err := e.App.Entities(ctx, store.EntityFilter{Kind: core.KindTV, ParentID: -1})
	if err != nil {
		return
	}
	for _, s := range ents {
		if ctx.Err() != nil {
			return
		}
		if _, err := e.RefreshSeries(ctx, s.ID); err != nil {
			e.Log.Warn("series refresh failed", "entity_id", s.ID, "err", err)
		}
		time.Sleep(200 * time.Millisecond)
	}
}
