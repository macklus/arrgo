// Package metanode maintains metadata providers in local meta-<provider>.db databases and
// publishes them as signed metadata packs (a full "lite" pack plus deltas) that friends'
// instances import, so they resolve metadata without calling the providers.
//
// Each provider is a Source:
//   - tmdb: daily ID exports (above a popularity threshold), details through the API, /changes;
//   - musicbrainz: the JSON dumps (release groups), re-imported when a new dump appears;
//   - openlibrary: the monthly works/authors dumps plus the daily recent changes;
//   - imdb: the IMDb TSV datasets (titles above a vote threshold, episodes) with TMDB ids
//     cross-referenced through Wikidata.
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
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/macklus/arrgo/internal/catalog/metadb"
	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/kit/pack"
)

// Source maintains one provider's data in its meta database.
type Source interface {
	Provider() string
	Kinds() []core.MediaKind
	// Sync brings db up to date. Records are stored with db.PutAt(…, now), which only
	// marks real changes, so the next delta pack carries just those.
	Sync(ctx context.Context, db *metadb.DB, now time.Time) error
}

// Node maintains and publishes one provider.
type Node struct {
	Source    Source
	DB        *metadb.DB
	Key       ed25519.PrivateKey
	Publisher func() string
	Dir       string // /config/packs/outgoing/meta/<provider>
	FullEvery time.Duration
	Log       *slog.Logger
	Now       func() time.Time

	mu sync.Mutex
}

// Provider is the name of the maintained provider.
func (n *Node) Provider() string { return n.Source.Provider() }

func (n *Node) now() time.Time {
	if n.Now != nil {
		return n.Now()
	}
	return time.Now()
}

// Index is index.json: the packs a node offers, oldest first.
type Index struct {
	// Providers is set on the node's top index.json (/packs/meta/index.json): the feeds of
	// each provider live under /packs/meta/<provider>/.
	Providers []string    `json:"providers,omitempty"`
	Provider  string      `json:"provider,omitempty"`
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

// StateLimited is the state key set ("true") on a catalog whose sync the debug mode cut.
const StateLimited = "limited"

// Sync brings the provider's database up to date.
func (n *Node) Sync(ctx context.Context) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	start := n.now()
	err := n.Source.Sync(ctx, n.DB, start)
	switch {
	case errors.Is(err, ErrLimit):
		// Debug mode: the catalog keeps only the records of this sync, and is marked as cut
		// so turning the debug mode off indexes it again from scratch.
		if _, err := n.DB.Sweep(ctx, n.Source.Kinds(), start); err != nil {
			return err
		}
		if err := n.DB.SetState(ctx, StateLimited, "true"); err != nil {
			return err
		}
	case err != nil:
		return fmt.Errorf("metanode %s: %w", n.Provider(), err)
	}
	if err := n.DB.SetState(ctx, "last_sync", strconv.FormatInt(start.Unix(), 10)); err != nil {
		return err
	}
	if n.Log != nil {
		// No count here: counting a big catalog reads millions of rows (the app counts it in
		// the background).
		n.Log.Info("metanode synced", "provider", n.Provider())
	}
	return nil
}

func (n *Node) readIndex() Index {
	var idx Index
	b, err := os.ReadFile(filepath.Join(n.Dir, "index.json"))
	if err == nil {
		_ = json.Unmarshal(b, &idx)
	}
	idx.Provider, idx.PubKey = n.Provider(), pack.PublicKey(n.Key)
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
		File: fmt.Sprintf("meta-%s-%s-%s.tar.zst", n.Provider(), kind, now.UTC().Format("20060102-150405"))}
	if since.IsZero() {
		ip.From = 0
	}
	m := pack.Manifest{Kind: pack.KindMetadata, Source: n.Provider(), From: strconv.FormatInt(ip.From, 10), To: strconv.FormatInt(ip.To, 10),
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
				n.Log.Warn("metanode sync failed", "provider", n.Provider(), "err", err)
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

// Directory serves the node's top index.json listing its providers, and each provider's
// feed under /<provider>/ (mounted at /packs/meta/).
func Directory(nodes []*Node) http.Handler {
	byName := map[string]*Node{}
	var names []string
	for _, n := range nodes {
		byName[n.Provider()] = n
		names = append(names, n.Provider())
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rest := strings.TrimPrefix(r.URL.Path, "/")
		if rest == "index.json" {
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(Index{Providers: names})
			return
		}
		prov, file, ok := strings.Cut(rest, "/")
		n := byName[prov]
		if !ok || n == nil {
			http.NotFound(w, r)
			return
		}
		r2 := r.Clone(r.Context())
		r2.URL.Path = "/" + file
		n.Handler().ServeHTTP(w, r2)
	})
}
