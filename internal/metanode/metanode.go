// Package metanode maintains one metadata provider in a local meta-<provider>.db and publishes
// it as signed metadata packs (a full "lite" pack plus daily deltas) that friends' instances
// import, so they resolve metadata without calling the provider.
//
// For TMDB the node seeds the database from the daily ID exports (titles above a popularity
// threshold, details fetched through the API) and keeps it current with /changes.
package metanode

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/metadata/metadb"
	"github.com/macklus/arrgo/internal/metadata/tmdb"
	"github.com/macklus/arrgo/internal/pack"
)

// Node maintains and publishes one provider.
type Node struct {
	Provider      string // tmdb
	TMDB          *tmdb.Client
	DB            *metadb.DB
	Key           ed25519.PrivateKey
	Publisher     func() string
	Dir           string // /config/packs/outgoing/meta
	ExportURL     string // TMDB daily exports base (tests)
	MinPopularity float64
	MaxItems      int // per kind on the first seed (0 = no limit)
	FullEvery     time.Duration
	Log           *slog.Logger
	Now           func() time.Time

	mu sync.Mutex
}

func (n *Node) now() time.Time {
	if n.Now != nil {
		return n.Now()
	}
	return time.Now()
}

// Index is index.json: the packs a node offers, oldest first.
type Index struct {
	Provider  string      `json:"provider"`
	Publisher string      `json:"publisher"`
	PubKey    string      `json:"pubkey"`
	Packs     []IndexPack `json:"packs"`
}

// IndexPack describes one published pack.
type IndexPack struct {
	File    string    `json:"file"`
	Full    bool      `json:"full"`
	From    int64     `json:"from"` // unix seconds
	To      int64     `json:"to"`
	Count   int       `json:"count"`
	Created time.Time `json:"created"`
}

var kinds = []core.MediaKind{core.KindMovie, core.KindTV}

// Sync seeds the database the first time and applies the provider's changes afterwards.
func (n *Node) Sync(ctx context.Context) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.Provider != "tmdb" || n.TMDB == nil {
		return fmt.Errorf("metanode: provider %q is not supported", n.Provider)
	}
	if !n.TMDB.Configured() {
		return errors.New("metanode: a TMDB API key is required")
	}
	last, _ := strconv.ParseInt(n.DB.State(ctx, "last_sync"), 10, 64)
	start := n.now()
	for _, k := range kinds {
		var ids []string
		var pops map[string]float64
		if last == 0 {
			entries, err := n.TMDB.ExportIDs(ctx, n.ExportURL, k, start.AddDate(0, 0, -1), n.MinPopularity)
			if err != nil {
				return err
			}
			sort.Slice(entries, func(i, j int) bool { return entries[i].Popularity > entries[j].Popularity })
			if n.MaxItems > 0 && len(entries) > n.MaxItems {
				entries = entries[:n.MaxItems]
			}
			pops = map[string]float64{}
			for _, e := range entries {
				id := strconv.FormatInt(e.ID, 10)
				ids = append(ids, id)
				pops[id] = e.Popularity
			}
		} else {
			since := time.Unix(last, 0).Add(-time.Hour)
			if start.Sub(since) > 13*24*time.Hour {
				since = start.Add(-13 * 24 * time.Hour)
			}
			changed, err := n.TMDB.Changes(ctx, k, since)
			if err != nil {
				return err
			}
			// Only refresh what the node already carries: new titles come with the next seed.
			for _, id := range changed {
				if _, err := n.DB.Get(ctx, k, id); err == nil {
					ids = append(ids, id)
				}
			}
		}
		if err := n.fetch(ctx, k, ids, pops); err != nil {
			return err
		}
	}
	if err := n.DB.SetState(ctx, "last_sync", strconv.FormatInt(start.Unix(), 10)); err != nil {
		return err
	}
	if n.Log != nil {
		n.Log.Info("metanode synced", "provider", n.Provider, "entities", n.DB.Count(ctx))
	}
	return nil
}

func (n *Node) fetch(ctx context.Context, k core.MediaKind, ids []string, pops map[string]float64) error {
	batch := make([]metadb.Record, 0, 100)
	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		err := n.DB.PutAt(ctx, batch, n.now())
		batch = batch[:0]
		return err
	}
	for _, id := range ids {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		e, err := n.TMDB.Get(ctx, k, id)
		var ra *core.RetryAfterError
		if errors.As(err, &ra) {
			time.Sleep(ra.After)
			e, err = n.TMDB.Get(ctx, k, id)
		}
		if errors.Is(err, core.ErrNotFound) {
			batch = append(batch, metadb.Record{Kind: k, ID: id, Deleted: true})
			continue
		}
		if err != nil {
			return err
		}
		batch = append(batch, metadb.Record{Kind: k, ID: id, Popularity: pops[id], Entity: e})
		if len(batch) == cap(batch) {
			if err := flush(); err != nil {
				return err
			}
		}
	}
	return flush()
}

func (n *Node) readIndex() Index {
	var idx Index
	b, err := os.ReadFile(filepath.Join(n.Dir, "index.json"))
	if err == nil {
		_ = json.Unmarshal(b, &idx)
	}
	idx.Provider, idx.PubKey = n.Provider, pack.PublicKey(n.Key)
	if n.Publisher != nil {
		idx.Publisher = n.Publisher()
	}
	return idx
}

// Publish writes a delta pack with what changed since the last publication, or a full pack
// the first time and every FullEvery. It returns the new pack, or nothing when nothing changed.
func (n *Node) Publish(ctx context.Context) (*IndexPack, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if err := os.MkdirAll(n.Dir, 0o750); err != nil {
		return nil, err
	}
	idx := n.readIndex()
	now := n.now()
	var lastTo, lastFull int64
	for _, p := range idx.Packs {
		lastTo = max(lastTo, p.To)
		if p.Full {
			lastFull = max(lastFull, p.To)
		}
	}
	every := n.FullEvery
	if every == 0 {
		every = 7 * 24 * time.Hour
	}
	full := lastFull == 0 || now.Sub(time.Unix(lastFull, 0)) >= every
	since := time.Unix(lastTo, 0)
	if full {
		since = time.Time{}
	}
	recs, err := n.DB.Since(ctx, since)
	if err != nil {
		return nil, err
	}
	if len(recs) == 0 && !full {
		return nil, nil
	}
	ndjson, err := metadb.EncodeRecords(recs)
	if err != nil {
		return nil, err
	}
	kind := "delta"
	if full {
		kind = "full"
	}
	ip := IndexPack{Full: full, From: since.Unix(), To: now.Unix(), Count: len(recs), Created: now.UTC(),
		File: fmt.Sprintf("meta-%s-%s-%s.tar.zst", n.Provider, kind, now.UTC().Format("20060102-150405"))}
	if since.IsZero() {
		ip.From = 0
	}
	m := pack.Manifest{Kind: pack.KindMetadata, Source: n.Provider, From: strconv.FormatInt(ip.From, 10), To: strconv.FormatInt(ip.To, 10),
		Full: full, Count: len(recs), Publisher: idx.Publisher}
	f, err := os.Create(filepath.Join(n.Dir, ip.File))
	if err != nil {
		return nil, err
	}
	if err := pack.Write(f, &m, ndjson, n.Key); err != nil {
		f.Close()
		return nil, err
	}
	if err := f.Close(); err != nil {
		return nil, err
	}
	idx.Packs = append(idx.Packs, ip)
	// Keep the newest full pack and the deltas after it.
	newestFull := newestFullOf(idx.Packs)
	var keep []IndexPack
	for _, p := range idx.Packs {
		if p == newestFull || !p.Full && p.From >= newestFull.To {
			keep = append(keep, p)
		} else {
			_ = os.Remove(filepath.Join(n.Dir, p.File))
		}
	}
	idx.Packs = keep
	b, _ := json.MarshalIndent(idx, "", "  ")
	tmp := filepath.Join(n.Dir, "index.json.tmp")
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return nil, err
	}
	if err := os.Rename(tmp, filepath.Join(n.Dir, "index.json")); err != nil {
		return nil, err
	}
	if n.Log != nil {
		n.Log.Info("metadata pack published", "file", ip.File, "full", full, "records", len(recs))
	}
	return &ip, nil
}

// newestFullOf returns the newest full pack of a list.
func newestFullOf(ps []IndexPack) IndexPack {
	var best IndexPack
	for _, p := range ps {
		if p.Full && p.To >= best.To {
			best = p
		}
	}
	return best
}

// Handler serves index.json and the packs, read-only (mounted at /packs/meta/).
func (n *Node) Handler() http.Handler {
	fs := http.FileServer(http.Dir(n.Dir))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(r.URL.Path, "/")
		if name != "index.json" && !(strings.HasPrefix(name, "meta-") && strings.HasSuffix(name, ".tar.zst")) || strings.Contains(name, "/") {
			http.NotFound(w, r)
			return
		}
		fs.ServeHTTP(w, r)
	})
}

// Run syncs and publishes every interval until ctx ends.
func (n *Node) Run(ctx context.Context, every time.Duration) {
	for {
		if err := n.Sync(ctx); err != nil {
			if n.Log != nil {
				n.Log.Warn("metanode sync failed", "err", err)
			}
		} else if _, err := n.Publish(ctx); err != nil && n.Log != nil {
			n.Log.Warn("metanode publish failed", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(every):
		}
	}
}
