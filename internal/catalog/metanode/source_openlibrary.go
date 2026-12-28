package metanode

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/macklus/arrgo/internal/catalog/metadb"
	"github.com/macklus/arrgo/internal/catalog/providers/openlibrary"
	"github.com/macklus/arrgo/internal/core"
)

// DefaultOpenLibraryDumps is where Open Library publishes its monthly dumps.
const DefaultOpenLibraryDumps = "https://openlibrary.org/data"

// OpenLibrarySource mirrors Open Library works (books) from the monthly works and authors
// dumps, and between dumps refreshes the works it carries that appear in the recent
// changes feed.
type OpenLibrarySource struct {
	DumpURL      string // dumps base ("" = Open Library's)
	APIURL       string // site for recent changes and works ("" = openlibrary.org)
	RequireCover bool   // skip works without a cover (most of them are stubs)
	MaxItems     int    // works kept from a dump (0 = no limit)
	MaxChanges   int    // works refreshed per sync from recent changes (default 2000)
	Client       *http.Client
	API          *openlibrary.Client
	Log          *slog.Logger
}

func (s *OpenLibrarySource) Provider() string        { return "openlibrary" }
func (s *OpenLibrarySource) Kinds() []core.MediaKind { return []core.MediaKind{core.KindBook} }

func (s *OpenLibrarySource) dumps() string {
	if s.DumpURL == "" {
		return DefaultOpenLibraryDumps
	}
	return strings.TrimRight(s.DumpURL, "/")
}

func (s *OpenLibrarySource) site() string {
	if s.APIURL == "" {
		return openlibrary.DefaultURL
	}
	return strings.TrimRight(s.APIURL, "/")
}

// Sync imports a new works dump when one is published, then applies recent changes.
func (s *OpenLibrarySource) Sync(ctx context.Context, db *metadb.DB, now time.Time) error {
	// "…_latest" redirects to the dated file: its name identifies the dump.
	resp, err := head(ctx, s.Client, s.dumps()+"/ol_dump_works_latest.txt.gz")
	if err != nil {
		return err
	}
	name := path.Base(resp.Request.URL.Path)
	if name != db.State(ctx, "dump") {
		if err := s.importDump(ctx, db, now, name); err != nil {
			return err
		}
		// Changes older than the dump are in it.
		return db.SetState(ctx, "changes_day", now.UTC().Format("2006-01-02"))
	}
	return s.applyChanges(ctx, db, now)
}

// lines streams the records of a gzipped dump: type, key, revision, last_modified, JSON.
func (s *OpenLibrarySource) lines(ctx context.Context, file string, fn func(cols [][]byte) error) error {
	resp, err := open(ctx, s.Client, s.dumps()+"/"+file)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	zr, err := gzip.NewReader(bufio.NewReaderSize(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	sc := bufio.NewScanner(zr)
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	for sc.Scan() {
		cols := bytes.SplitN(sc.Bytes(), []byte{'\t'}, 5)
		if len(cols) < 5 {
			continue
		}
		if err := fn(cols); err != nil {
			return err
		}
	}
	return sc.Err()
}

func (s *OpenLibrarySource) importDump(ctx context.Context, db *metadb.DB, now time.Time, name string) error {
	// Author names first, into the scratch table (there are millions).
	if err := db.ClearScratch(ctx); err != nil {
		return err
	}
	var kv [][2]string
	stage(ctx, 1, 2, "ol_dump_authors_latest.txt.gz")
	err := s.lines(ctx, "ol_dump_authors_latest.txt.gz", func(cols [][]byte) error {
		var a struct {
			Name string `json:"name"`
		}
		if json.Unmarshal(cols[4], &a) != nil || a.Name == "" {
			return nil
		}
		kv = append(kv, [2]string{string(cols[1]), a.Name})
		if len(kv) >= 5000 {
			err := db.SetScratch(ctx, kv)
			kv = kv[:0]
			return err
		}
		return nil
	})
	if err == nil && len(kv) > 0 {
		err = db.SetScratch(ctx, kv)
	}
	if err != nil {
		return fmt.Errorf("openlibrary authors: %w", err)
	}
	author := func(key string) string { return db.Scratch(ctx, key) }
	bt := newBatcher(db, now)
	stage(ctx, 2, 2, "ol_dump_works_latest.txt.gz")
	err = s.lines(ctx, "ol_dump_works_latest.txt.gz", func(cols [][]byte) error {
		if s.MaxItems > 0 && bt.n >= s.MaxItems {
			return nil
		}
		if string(cols[0]) != "/type/work" {
			return nil
		}
		e, cover, ok := openlibrary.DumpWork(cols[4], author)
		if !ok || s.RequireCover && !cover {
			return nil
		}
		return bt.add(ctx, metadb.Record{Kind: core.KindBook, ID: e.IDs["olid"], Entity: &e})
	})
	if err == nil {
		finishing(ctx, StepSaving)
		err = bt.flush(ctx)
	}
	if err != nil {
		return fmt.Errorf("openlibrary works: %w", err)
	}
	finishing(ctx, StepSweeping)
	removed, err := db.Sweep(ctx, s.Kinds(), now)
	if err != nil {
		return err
	}
	if err := db.ClearScratch(ctx); err != nil {
		return err
	}
	if s.Log != nil {
		s.Log.Info("openlibrary dump imported", "dump", name, "works", bt.n, "removed", removed)
	}
	return db.SetState(ctx, "dump", name)
}

// changeWorkers is how many changed works are asked at a time.
var changeWorkers = 3

// applyChanges refreshes, through the API, the carried works edited since the last day
// applied (one recentchanges page set per day, up to yesterday).
func (s *OpenLibrarySource) applyChanges(ctx context.Context, db *metadb.DB, now time.Time) error {
	if s.API == nil {
		return nil
	}
	limit := s.MaxChanges
	if limit <= 0 {
		limit = 2000
	}
	day, err := time.Parse("2006-01-02", db.State(ctx, "changes_day"))
	if err != nil {
		day = now.UTC().AddDate(0, 0, -1)
	}
	today := now.UTC().Truncate(24 * time.Hour)
	seen := map[string]bool{}
	var keys []string
	for ; day.Before(today) && len(keys) < limit; day = day.AddDate(0, 0, 1) {
		for offset := 0; ; offset += 1000 {
			var changes []struct {
				Changes []struct {
					Key string `json:"key"`
				} `json:"changes"`
			}
			u := fmt.Sprintf("%s/recentchanges/%s.json?limit=1000&offset=%d", s.site(), day.Format("2006/01/02"), offset)
			resp, err := open(ctx, s.Client, u)
			if err != nil {
				return err
			}
			err = json.NewDecoder(resp.Body).Decode(&changes)
			resp.Body.Close()
			if err != nil {
				return fmt.Errorf("openlibrary changes %s: %w", day.Format("2006-01-02"), err)
			}
			for _, c := range changes {
				for _, k := range c.Changes {
					id, ok := strings.CutPrefix(k.Key, "/works/")
					if !ok || seen[id] {
						continue
					}
					seen[id] = true
					if _, err := db.Get(ctx, core.KindBook, id); err == nil {
						keys = append(keys, id)
					}
				}
			}
			if len(changes) < 1000 {
				break
			}
		}
	}
	if len(keys) > limit {
		keys = keys[:limit]
	}
	// A few works at a time: the client spaces the calls under Open Library's limit, and
	// asking ahead hides how long each answer takes (often longer than the spacing).
	type got struct {
		e   *core.Entity
		err error
	}
	bt := newBatcher(db, now)
	err = eachParallel(ctx, changeWorkers, keys, func(ctx context.Context, id string) got {
		e, err := s.API.Get(ctx, core.KindBook, id)
		return got{e, err}
	}, func(id string, g got) error {
		if g.err != nil {
			if s.Log != nil {
				s.Log.Debug("openlibrary change skipped", "work", id, "err", g.err)
			}
			return nil
		}
		return bt.add(ctx, metadb.Record{Kind: core.KindBook, ID: id, Entity: g.e})
	})
	if err != nil {
		return err
	}
	if err := bt.flush(ctx); err != nil {
		return err
	}
	return db.SetState(ctx, "changes_day", day.Format("2006-01-02"))
}
