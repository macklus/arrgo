package metanode

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sort"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/time/rate"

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
	// Rate and Workers bound the API calls: requests per second and at a time (0 = TMDBRate,
	// TMDBWorkers).
	Rate    float64
	Workers int
	Log     *slog.Logger // titles skipped after their retries (nil = not logged)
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

// TMDB's limit is "somewhere in the 40 requests per second range" per IP, with up to 20
// connections (developer.themoviedb.org/docs/rate-limiting). The catalog asks 10% below it,
// from fewer connections than allowed.
const (
	TMDBRateLimit = 40                     // requests per second TMDB allows
	TMDBRate      = TMDBRateLimit * 9 / 10 // what the catalog asks: 36
	TMDBWorkers   = 16                     // requests at a time (TMDB allows 20 connections)
)

// A title whose request fails for a passing reason (a timeout, a server error) is asked again
// after tmdbRetryWait, doubling each time, up to tmdbRetries times; then it is skipped with a
// warning and the run goes on. tmdbMaxFailedInARow skipped in a row mean TMDB itself is
// failing: the run stops with the error.
var (
	tmdbRetries         = 4
	tmdbRetryWait       = 2 * time.Second
	tmdbMaxFailedInARow = 50
)

type tmdbResult struct {
	id  string
	e   *core.Entity
	err error
}

// fetch asks the details of ids in parallel, at most Rate requests per second (TMDBRate when
// 0) from Workers connections (TMDBWorkers when 0), and stores them as they arrive. A 429
// pauses every request for the time TMDB asks.
func (s *TMDBSource) fetch(ctx context.Context, db *metadb.DB, now time.Time, k core.MediaKind, ids []string, pops map[string]float64) error {
	if pops != nil {
		// First seed: titles already stored come from an interrupted seed (one API call per
		// title, hours for the whole catalog): continue where it stopped.
		todo := ids[:0:0]
		for _, id := range ids {
			if _, err := db.Get(ctx, k, id); err != nil {
				todo = append(todo, id)
			}
		}
		ids = todo
	}
	rps, workers := s.Rate, s.Workers
	if rps <= 0 {
		rps = TMDBRate
	}
	if workers <= 0 {
		workers = TMDBWorkers
	}
	client := *s.TMDB
	if client.HTTP == nil {
		// Keep the connections open between requests (the default keeps 2 per host).
		tr := http.DefaultTransport.(*http.Transport).Clone()
		tr.MaxIdleConnsPerHost, tr.MaxConnsPerHost = workers, workers
		client.HTTP = &http.Client{Timeout: 20 * time.Second, Transport: tr}
	}
	limiter := rate.NewLimiter(rate.Limit(rps), 1)
	var pausedUntil atomic.Int64 // Unix nanoseconds: TMDB asked to wait (429)
	wait := func(ctx context.Context) error {
		if d := time.Until(time.Unix(0, pausedUntil.Load())); d > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(d):
			}
		}
		return limiter.Wait(ctx)
	}

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	jobs := make(chan string)
	results := make(chan tmdbResult, workers)
	var wg sync.WaitGroup
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for id := range jobs {
				var e *core.Entity
				var err error
				for try, temp := 0, 0; ; try++ {
					if err = wait(ctx); err != nil {
						break
					}
					e, err = client.Get(ctx, k, id)
					if core.IsTemporary(err) && temp < tmdbRetries {
						// Only this request waits: the others are not failing.
						select {
						case <-ctx.Done():
						case <-time.After(tmdbRetryWait << temp):
						}
						temp++
						continue
					}
					var ra *core.RetryAfterError
					if !errors.As(err, &ra) || try == 5 {
						break
					}
					// Everyone waits, not just this request.
					until := time.Now().Add(ra.After).UnixNano()
					for {
						cur := pausedUntil.Load()
						if cur >= until || pausedUntil.CompareAndSwap(cur, until) {
							break
						}
					}
				}
				select {
				case results <- tmdbResult{id: id, e: e, err: err}:
				case <-ctx.Done():
					return
				}
			}
		}()
	}
	go func() {
		defer close(jobs)
		for _, id := range ids {
			select {
			case jobs <- id:
			case <-ctx.Done():
				return
			}
		}
	}()
	go func() { wg.Wait(); close(results) }()

	b := newBatcher(db, now)
	var failed error
	done, skipped, inARow := 0, 0, 0
	for r := range results {
		if failed != nil {
			continue // draining after an error
		}
		done++
		if done%50 == 0 {
			advance(ctx, int64(done), int64(len(ids)))
		}
		var err error
		switch {
		case errors.Is(r.err, core.ErrNotFound):
			err = b.add(ctx, metadb.Record{Kind: k, ID: r.id, Deleted: true})
		case core.IsTemporary(r.err) && ctx.Err() == nil:
			// Still failing after its retries: skipped, unless TMDB fails for every title.
			skipped++
			if inARow++; inARow >= tmdbMaxFailedInARow {
				err = fmt.Errorf("%d titles in a row failed, TMDB may be down: %w", inARow, r.err)
			} else if s.Log != nil {
				s.Log.Warn("tmdb catalog: title skipped after its retries", "kind", k, "id", r.id, "err", r.err)
			}
			if err != nil {
				failed = err
				cancel()
			}
			continue
		case r.err != nil:
			err = r.err
		default:
			pop := pops[r.id]
			if pops == nil { // a refresh keeps the popularity it had
				pop = db.Popularity(ctx, k, r.id)
			}
			err = b.add(ctx, metadb.Record{Kind: k, ID: r.id, Popularity: pop, Entity: r.e})
		}
		inARow = 0
		if err != nil {
			failed = err
			cancel()
		}
	}
	if failed != nil {
		if !errors.Is(failed, ErrLimit) {
			// Keep what arrived: the next run continues from there.
			_ = b.flush(context.WithoutCancel(ctx))
		}
		return failed
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if skipped > 0 && s.Log != nil {
		s.Log.Warn("tmdb catalog: titles skipped after their retries; they are asked again when they next change", "kind", k, "skipped", skipped)
	}
	finishing(ctx, StepSaving)
	return b.flush(ctx)
}
