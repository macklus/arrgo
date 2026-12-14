package metanode

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/metadata/anilist"
	"github.com/macklus/arrgo/internal/metadata/metadb"
	"github.com/macklus/arrgo/internal/metadata/tvmaze"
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
		entries, err := s.API.Index(ctx, page)
		if errors.Is(err, core.ErrNotFound) {
			break // past the last page
		}
		if err != nil {
			return fmt.Errorf("tvmaze index page %d: %w", page, err)
		}
		pages++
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
		entries, more, err := s.API.Page(ctx, page)
		if err != nil {
			return fmt.Errorf("anilist page %d: %w", page, err)
		}
		pages++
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
