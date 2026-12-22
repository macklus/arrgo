package metanode

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/macklus/arrgo/internal/kit/fetch"
	"github.com/macklus/arrgo/internal/kit/schedule"

	"github.com/macklus/arrgo/internal/catalog/metadb"
	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/kit/pack"
	"github.com/macklus/arrgo/internal/store"
)

// Subscriber imports the metadata packs published by friends' metanodes into the local
// meta-<provider>.db. Feeds are base URLs that serve index.json (…/packs/meta/).
type Subscriber struct {
	DBs   map[string]*metadb.DB // by provider
	App   store.App             // publishers (trust on first use)
	Feeds func() []string
	Fetch core.Fetcher
	Log   *slog.Logger
}

func (s *Subscriber) get(ctx context.Context, u string) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	var resp *http.Response
	if s.Fetch != nil {
		resp, err = s.Fetch.Do(ctx, req)
	} else {
		resp, err = (&http.Client{Timeout: 10 * time.Minute}).Do(req)
		err = fetch.RedactErr(err)
	}
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("GET %s: HTTP %d", u, resp.StatusCode)
	}
	return resp.Body, nil
}

// SyncFeed applies the packs of one feed that are newer than what was applied from it.
// It returns how many records were stored.
func (s *Subscriber) SyncFeed(ctx context.Context, feed string) (int, error) {
	base := strings.TrimRight(feed, "/")
	body, err := s.get(ctx, base+"/index.json")
	if err != nil {
		return 0, err
	}
	var idx Index
	err = json.NewDecoder(io.LimitReader(body, 8<<20)).Decode(&idx)
	body.Close()
	if err != nil {
		return 0, fmt.Errorf("feed %s: %w", feed, err)
	}
	if idx.Provider == "" && len(idx.Providers) > 0 {
		// A node's directory: one feed per provider it maintains.
		total := 0
		var errs []error
		for _, p := range idx.Providers {
			if _, ok := s.DBs[p]; !ok || strings.ContainsAny(p, "/.") {
				continue
			}
			n, err := s.SyncFeed(ctx, base+"/"+p)
			total += n
			if err != nil {
				errs = append(errs, err)
			}
		}
		return total, errors.Join(errs...)
	}
	db, ok := s.DBs[idx.Provider]
	if !ok {
		return 0, fmt.Errorf("feed %s offers provider %q, unknown here", feed, idx.Provider)
	}
	if err := s.trust(ctx, idx.PubKey, idx.Publisher); err != nil {
		return 0, err
	}
	stateKey := "feed:" + base
	applied, _ := strconv.ParseInt(db.State(ctx, stateKey), 10, 64)
	// What to apply: the newest full pack when nothing (or too old) was applied, then deltas.
	var plan []IndexPack
	var newestFull IndexPack
	for _, p := range idx.Packs {
		if p.Full && p.To >= newestFull.To {
			newestFull = p
		}
	}
	// A full pack when nothing was applied yet, or when the deltas no longer reach back to
	// what was applied (the node pruned them).
	if newestFull.File != "" && (applied == 0 || applied < newestFull.From) {
		plan = append(plan, newestFull)
		applied = newestFull.To
	}
	for _, p := range idx.Packs {
		if !p.Full && p.From >= applied-1 && p.To > applied {
			plan = append(plan, p)
		}
	}
	total := 0
	for _, p := range plan {
		if strings.Contains(p.File, "/") {
			return total, fmt.Errorf("bad pack name %q", p.File)
		}
		r, err := s.get(ctx, base+"/"+p.File)
		if err != nil {
			return total, err
		}
		m, ndjson, err := pack.Read(r)
		r.Close()
		if err != nil {
			return total, fmt.Errorf("%s: %w", p.File, err)
		}
		if m.Kind != pack.KindMetadata || m.Source != idx.Provider || m.PubKey != idx.PubKey {
			return total, fmt.Errorf("%s: not a %s metadata pack of this publisher", p.File, idx.Provider)
		}
		recs, err := metadb.DecodeRecords(ndjson)
		if err != nil {
			return total, err
		}
		if err := db.Put(ctx, recs); err != nil {
			return total, err
		}
		total += len(recs)
		if err := db.SetState(ctx, stateKey, strconv.FormatInt(p.To, 10)); err != nil {
			return total, err
		}
	}
	if s.Log != nil && total > 0 {
		s.Log.Info("metadata packs applied", "feed", feed, "records", total)
	}
	return total, nil
}

// trust applies trust on first use to the feed's publisher. Feeds are configured by an admin,
// so a new publisher is trusted; a known name with another key, or a blocked key, is refused.
func (s *Subscriber) trust(ctx context.Context, pubkey, name string) error {
	if pubkey == "" {
		return errors.New("the feed has no publisher key")
	}
	if p, err := s.App.Publisher(ctx, pubkey); err == nil {
		if p.Trust == "blocked" {
			return fmt.Errorf("publisher %s is blocked", p.Name)
		}
		return nil
	}
	if name == "" {
		name = pack.Fingerprint(pubkey)
	}
	if other, err := s.App.PublisherByName(ctx, name); err == nil && other.PubKey != pubkey {
		return fmt.Errorf("publisher %q is already known with another key", name)
	}
	return s.App.SavePublisher(ctx, store.Publisher{PubKey: pubkey, Name: name, Trust: "auto"})
}

// Sync applies every configured feed. Errors are logged per feed.
func (s *Subscriber) Sync(ctx context.Context) (int, error) {
	if s.Feeds == nil {
		return 0, nil
	}
	total := 0
	var errs []error
	for _, f := range s.Feeds() {
		n, err := s.SyncFeed(ctx, f)
		total += n
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", f, err))
			if s.Log != nil {
				s.Log.Warn("metadata feed failed", "feed", f, "err", err)
			}
		}
	}
	return total, errors.Join(errs...)
}

// Run syncs at start and then every interval, aligned to the background cycle, until ctx ends.
func (s *Subscriber) Run(ctx context.Context, every time.Duration) {
	_, _ = s.Sync(ctx)
	schedule.Every(ctx, every, func(ctx context.Context) { _, _ = s.Sync(ctx) })
}
