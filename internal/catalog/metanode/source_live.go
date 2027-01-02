package metanode

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/macklus/arrgo/internal/catalog/metadb"
	"github.com/macklus/arrgo/internal/catalog/providers/anilist"
	"github.com/macklus/arrgo/internal/catalog/providers/libretro"
	"github.com/macklus/arrgo/internal/catalog/providers/tvmaze"
	"github.com/macklus/arrgo/internal/core"
)

// Local copies of live providers that can list their whole catalogue page by page: TVmaze
// (every show, 250 per page) and AniList (every anime, 50 per page). Each sync reads the
// whole list again (minutes), so shows that left the provider are swept. Episodes and
// details are still asked live.

// maxPages stops a runaway listing (TVmaze has about 400 pages, AniList about 450).
const maxPages = 5000

// TVmazeSource copies TVmaze's show index.
type TVmazeSource struct {
	API *tvmaze.Client
}

func (s *TVmazeSource) Provider() string        { return "tvmaze" }
func (s *TVmazeSource) Kinds() []core.MediaKind { return []core.MediaKind{core.KindTV} }

func (s *TVmazeSource) Sync(ctx context.Context, db *metadb.DB, now time.Time) error {
	bt := newBatcher(db, now)
	pages, err := pagesParallel(ctx, 0, func(ctx context.Context, page int) ([]tvmaze.IndexEntry, bool, error) {
		var entries []tvmaze.IndexEntry
		err := retryLimited(ctx, func() error {
			var err error
			entries, err = s.API.Index(ctx, page)
			return err
		})
		if errors.Is(err, core.ErrNotFound) {
			return nil, true, nil // past the last page
		}
		if err != nil {
			return nil, false, fmt.Errorf("tvmaze index page %d: %w", page, err)
		}
		return entries, false, nil
	}, func(entries []tvmaze.IndexEntry) error {
		advance(ctx, int64(bt.n+len(entries)), 0) // TVmaze does not say how many pages there are
		for _, e := range entries {
			if err := bt.add(ctx, liveRecord(e.Entity, "tvmaze", e.Popularity)); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	return finishLive(ctx, db, bt, s.Kinds(), now, pages)
}

// AniListSource copies AniList's anime catalogue.
type AniListSource struct {
	API *anilist.Client
}

func (s *AniListSource) Provider() string { return "anilist" }
func (s *AniListSource) Kinds() []core.MediaKind {
	return []core.MediaKind{core.KindTV, core.KindMovie}
}

// Sync reads the catalogue page after page by id (each page asks for the ids after the last
// one read: AniList refuses plain pages past the first 5,000 results), so pages are read one
// at a time; AniList's rate limit sets the pace anyway.
func (s *AniListSource) Sync(ctx context.Context, db *metadb.DB, now time.Time) error {
	bt := newBatcher(db, now)
	var after int64
	pages := 0
	for more := true; more && pages < maxPages; {
		var entries []anilist.IndexEntry
		err := retryLimited(ctx, func() error {
			var err error
			entries, more, after, err = s.API.Page(ctx, after)
			return err
		})
		if err != nil {
			return fmt.Errorf("anilist page %d (ids after %d): %w", pages+1, after, err)
		}
		pages++
		advance(ctx, int64(bt.n+len(entries)), 0) // AniList only says whether there is a next page
		for _, e := range entries {
			if err := bt.add(ctx, liveRecord(e.Entity, "anilist", e.Popularity)); err != nil {
				return err
			}
		}
	}
	return finishLive(ctx, db, bt, s.Kinds(), now, pages)
}

// pageWorkers is how many pages of a listing are asked at a time. The client's spacing keeps
// the provider's rate (10% below its limit); asking ahead only hides the time each answer
// takes, which on big pages is longer than the spacing.
var pageWorkers = 3

type pageResult[T any] struct {
	page    int
	entries []T
	last    bool
	err     error
}

// pagesParallel reads a listing of unknown length from page first on: pageWorkers pages are
// asked at a time, at most twice that many ahead of the last page handled, and each is handed
// to handle in order, in the caller's goroutine, as a plain loop would. The page fetch says is
// the last one ends the listing (what was asked after it is dropped); an error ends it too.
// It returns the pages read.
func pagesParallel[T any](ctx context.Context, first int, fetch func(ctx context.Context, page int) ([]T, bool, error), handle func([]T) error) (int, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	ahead := make(chan struct{}, 2*pageWorkers) // pages asked and not handled yet
	jobs := make(chan int)
	results := make(chan pageResult[T], 2*pageWorkers)
	go func() {
		defer close(jobs)
		for p := first; p < first+maxPages; p++ {
			select {
			case ahead <- struct{}{}:
			case <-ctx.Done():
				return
			}
			select {
			case jobs <- p:
			case <-ctx.Done():
				return
			}
		}
	}()
	var wg sync.WaitGroup
	for range pageWorkers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for p := range jobs {
				entries, last, err := fetch(ctx, p)
				select {
				case results <- pageResult[T]{page: p, entries: entries, last: last, err: err}:
				case <-ctx.Done():
					return
				}
			}
		}()
	}
	go func() { wg.Wait(); close(results) }()

	pending := map[int]pageResult[T]{}
	want, pages := first, 0
	var failed error
	done := false
	for r := range results {
		if done || failed != nil {
			continue // draining
		}
		pending[r.page] = r
		for {
			cur, ok := pending[want]
			if !ok {
				break
			}
			delete(pending, want)
			want++
			<-ahead
			if cur.err != nil {
				failed = cur.err
				cancel()
				break
			}
			pages++
			if err := handle(cur.entries); err != nil {
				failed = err
				cancel()
				break
			}
			if cur.last {
				done = true
				cancel()
				break
			}
		}
	}
	if failed != nil {
		return pages, failed
	}
	if !done && want < first+maxPages {
		return pages, ctx.Err() // cancelled from outside
	}
	return pages, nil
}

// Retries of a rate-limited page, and the longest wait honoured.
const (
	limitRetries = 5
	maxLimitWait = 5 * time.Minute
)

// limitPause is added to the wait a provider asks for (tests set it to zero).
var limitPause = 2 * time.Second

// retryLimited runs fn again when the provider answers "rate limited", after the wait it asks
// for (Retry-After), so a long listing slows down instead of failing.
func retryLimited(ctx context.Context, fn func() error) error {
	for try := 0; ; try++ {
		err := fn()
		var ra *core.RetryAfterError
		if !errors.As(err, &ra) || try >= limitRetries {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(min(ra.After, maxLimitWait) + limitPause):
		}
	}
}

func liveRecord(e core.Entity, key string, pop float64) metadb.Record {
	e.Children = nil
	return metadb.Record{Kind: e.Kind, ID: e.IDs[key], Popularity: pop, Entity: &e}
}

// finishLive writes the last batch and removes what the full listing no longer has. An
// empty listing is an error, so a provider outage never empties the copy.
func finishLive(ctx context.Context, db *metadb.DB, bt *batcher, kinds []core.MediaKind, now time.Time, pages int) error {
	finishing(ctx, StepSaving)
	if err := bt.flush(ctx); err != nil {
		return err
	}
	if pages == 0 || bt.n == 0 {
		return errors.New("the provider listed nothing")
	}
	finishing(ctx, StepSweeping)
	_, err := db.Sweep(ctx, kinds, now)
	return err
}

// datWorkers is how many platform DATs are downloaded at a time. GitHub publishes no limit
// for raw files; a few at a time is polite and hides the latency of the small ones.
var datWorkers = 4

// LibretroSource copies the game DATs of libretro-database (No-Intro, Redump, FBNeo...):
// one entity per title and platform, and the hashes of every known dump, which mark
// imported ROMs and discs as verified. Each sync reads every platform again (DATs change
// weekly at most); a platform that fails is logged and keeps what it had (no sweep then).
type LibretroSource struct {
	API *libretro.Client
	Log *slog.Logger
}

func (s *LibretroSource) Provider() string        { return "libretro" }
func (s *LibretroSource) Kinds() []core.MediaKind { return []core.MediaKind{core.KindGame} }

func (s *LibretroSource) Sync(ctx context.Context, db *metadb.DB, now time.Time) error {
	slugs := make([]string, 0, len(libretro.Systems))
	for slug := range libretro.Systems {
		slugs = append(slugs, slug)
	}
	slices.Sort(slugs)
	bt := newBatcher(db, now)
	failed, handled := 0, 0
	stage(ctx, 1, 1, "platforms")
	type got struct {
		games []libretro.Game
		err   error
	}
	err := eachParallel(ctx, datWorkers, slugs, func(ctx context.Context, slug string) got {
		games, err := s.API.Fetch(ctx, slug)
		return got{games, err}
	}, func(slug string, g got) error {
		handled++
		advance(ctx, int64(handled), int64(len(slugs)))
		games, err := g.games, g.err
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			failed++
			if s.Log != nil {
				s.Log.Warn("retro games catalog: platform not read", "platform", slug, "err", err)
			}
			return nil
		}
		ids := make([]string, 0, len(games))
		var hashes []metadb.ROMHash
		for _, g := range games {
			e := g.Entity
			if err := bt.add(ctx, metadb.Record{Kind: core.KindGame, ID: g.ID, Entity: &e}); err != nil {
				return err
			}
			ids = append(ids, g.ID)
			for _, r := range g.ROMs {
				hashes = append(hashes, metadb.ROMHash{SHA1: r.SHA1, CRC: r.CRC, Size: r.Size, Kind: core.KindGame, ID: g.ID, Name: r.Name})
			}
		}
		if err := bt.flush(ctx); err != nil {
			return err
		}
		return db.SetHashes(ctx, core.KindGame, ids, hashes)
	})
	if err != nil {
		return err
	}
	if bt.n == 0 {
		return errors.New("no platform could be read")
	}
	if failed > 0 {
		// The platforms that failed keep what they had: nothing is swept this time.
		return nil
	}
	finishing(ctx, StepSweeping)
	if _, err := db.Sweep(ctx, s.Kinds(), now); err != nil {
		return err
	}
	return db.PruneHashes(ctx)
}
