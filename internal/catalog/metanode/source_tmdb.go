package metanode

import (
	"context"
	"errors"
	"sort"
	"strconv"
	"time"

	"github.com/macklus/arrgo/internal/catalog/metadb"
	"github.com/macklus/arrgo/internal/catalog/providers/tmdb"
	"github.com/macklus/arrgo/internal/core"
)

// TMDBSource seeds movies and series from the daily ID exports (titles above a popularity
// threshold, details through the API) and keeps them current with /changes.
type TMDBSource struct {
	TMDB          *tmdb.Client
	ExportURL     string // daily exports base ("" = TMDB's)
	MinPopularity float64
	MaxItems      int // per kind on the first seed (0 = no limit)
}

func (s *TMDBSource) Provider() string        { return "tmdb" }
func (s *TMDBSource) Kinds() []core.MediaKind { return []core.MediaKind{core.KindMovie, core.KindTV} }

// Sync seeds the database the first time and applies the provider's changes afterwards.
func (s *TMDBSource) Sync(ctx context.Context, db *metadb.DB, now time.Time) error {
	if s.TMDB == nil || !s.TMDB.Configured() {
		return errors.New("a TMDB API key is required")
	}
	last, _ := strconv.ParseInt(db.State(ctx, "last_sync"), 10, 64)
	for ki, k := range s.Kinds() {
		var ids []string
		var pops map[string]float64
		if last == 0 {
			entries, err := s.TMDB.ExportIDs(ctx, s.ExportURL, k, now.AddDate(0, 0, -1), s.MinPopularity)
			if err != nil {
				return err
			}
			sort.Slice(entries, func(i, j int) bool { return entries[i].Popularity > entries[j].Popularity })
			if s.MaxItems > 0 && len(entries) > s.MaxItems {
				entries = entries[:s.MaxItems]
			}
			pops = map[string]float64{}
			for _, e := range entries {
				id := strconv.FormatInt(e.ID, 10)
				ids = append(ids, id)
				pops[id] = e.Popularity
			}
		} else {
			since := time.Unix(last, 0).Add(-time.Hour)
			if now.Sub(since) > 13*24*time.Hour {
				since = now.Add(-13 * 24 * time.Hour)
			}
			changed, err := s.TMDB.Changes(ctx, k, since)
			if err != nil {
				return err
			}
			// Only refresh what the node already carries: new titles come with the next seed.
			for _, id := range changed {
				if _, err := db.Get(ctx, k, id); err == nil {
					ids = append(ids, id)
				}
			}
		}
		stage(ctx, ki+1, len(s.Kinds()), string(k)+" titles")
		if err := s.fetch(ctx, db, now, k, ids, pops); err != nil {
			return err
		}
	}
	return nil
}

func (s *TMDBSource) fetch(ctx context.Context, db *metadb.DB, now time.Time, k core.MediaKind, ids []string, pops map[string]float64) error {
	b := newBatcher(db, now)
	for i, id := range ids {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if i%50 == 0 {
			advance(ctx, int64(i), int64(len(ids)))
		}
		if pops != nil {
			// First seed: titles already stored come from an interrupted seed (one API
			// call per title, hours for the whole catalog): continue where it stopped.
			if _, err := db.Get(ctx, k, id); err == nil {
				continue
			}
		}
		e, err := s.TMDB.Get(ctx, k, id)
		var ra *core.RetryAfterError
		if errors.As(err, &ra) {
			time.Sleep(ra.After)
			e, err = s.TMDB.Get(ctx, k, id)
		}
		if errors.Is(err, core.ErrNotFound) {
			if err := b.add(ctx, metadb.Record{Kind: k, ID: id, Deleted: true}); err != nil {
				return err
			}
			continue
		}
		if err != nil {
			return err
		}
		pop := pops[id]
		if pops == nil { // a refresh keeps the popularity it had
			pop = db.Popularity(ctx, k, id)
		}
		if err := b.add(ctx, metadb.Record{Kind: k, ID: id, Popularity: pop, Entity: e}); err != nil {
			return err
		}
	}
	return b.flush(ctx)
}
