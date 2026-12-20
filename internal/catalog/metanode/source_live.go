package metanode

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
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
	pages := 0
	for page := 0; page < maxPages; page++ {
		var entries []tvmaze.IndexEntry
		err := retryLimited(ctx, func() error {
			var err error
			entries, err = s.API.Index(ctx, page)
			return err
		})
		if errors.Is(err, core.ErrNotFound) {
			break // past the last page
		}
		if err != nil {
			return fmt.Errorf("tvmaze index page %d: %w", page, err)
		}
		pages++
		advance(ctx, int64(bt.n+len(entries)), 0) // TVmaze does not say how many pages there are
		for _, e := range entries {
			if err := bt.add(ctx, liveRecord(e.Entity, "tvmaze", e.Popularity)); err != nil {
				return err
			}
		}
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

func (s *AniListSource) Sync(ctx context.Context, db *metadb.DB, now time.Time) error {
	bt := newBatcher(db, now)
	pages := 0
	for page := 1; page <= maxPages; page++ {
		var entries []anilist.IndexEntry
		var more bool
		err := retryLimited(ctx, func() error {
			var err error
			entries, more, err = s.API.Page(ctx, page)
			return err
		})
		if err != nil {
			return fmt.Errorf("anilist page %d: %w", page, err)
		}
		pages++
		advance(ctx, int64(bt.n+len(entries)), 0) // AniList only says whether there is a next page
		for _, e := range entries {
			if err := bt.add(ctx, liveRecord(e.Entity, "anilist", e.Popularity)); err != nil {
				return err
			}
		}
		if !more {
			break
		}
	}
	return finishLive(ctx, db, bt, s.Kinds(), now, pages)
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
	if err := bt.flush(ctx); err != nil {
		return err
	}
	if pages == 0 || bt.n == 0 {
		return errors.New("the provider listed nothing")
	}
	_, err := db.Sweep(ctx, kinds, now)
	return err
}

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
	failed := 0
	stage(ctx, 1, 1, "platforms")
	for i, slug := range slugs {
		advance(ctx, int64(i), int64(len(slugs)))
		games, err := s.API.Fetch(ctx, slug)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			failed++
			if s.Log != nil {
				s.Log.Warn("retro games catalog: platform not read", "platform", slug, "err", err)
			}
			continue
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
		if err := db.SetHashes(ctx, core.KindGame, ids, hashes); err != nil {
			return err
		}
	}
	if bt.n == 0 {
		return errors.New("no platform could be read")
	}
	if failed > 0 {
		// The platforms that failed keep what they had: nothing is swept this time.
		return nil
	}
	if _, err := db.Sweep(ctx, s.Kinds(), now); err != nil {
		return err
	}
	return db.PruneHashes(ctx)
}
