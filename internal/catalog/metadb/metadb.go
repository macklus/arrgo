// Package metadb is a provider's metadata kept locally (meta-<provider>.db): filled by a
// metanode or by importing metadata packs, and read as the first metadata provider so an
// instance resolves movies without calling the provider's API.
package metadb

import (
	"bufio"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/kit/textnorm"
	"github.com/macklus/arrgo/internal/media"
	"github.com/macklus/arrgo/internal/store"
)

// DB is one meta-<provider>.db.
type DB struct {
	*store.DB
	Provider string // tmdb, musicbrainz, openlibrary
	Kinds_   []core.MediaKind

	scratchMu sync.Mutex
	scratch   *store.DB // <path>.scratch: temporary values of a dump import
}

// Open opens (and migrates) a meta database.
func Open(ctx context.Context, path, provider string, kinds []core.MediaKind) (*DB, error) {
	db, err := store.OpenMigrated(ctx, path, "meta")
	if err != nil {
		return nil, err
	}
	d := &DB{DB: db, Provider: provider, Kinds_: kinds}
	// The provider is written inside, so a database file imported later can be checked.
	if d.State(ctx, StateProvider) == "" {
		if err := d.SetState(ctx, StateProvider, provider); err != nil {
			db.Close()
			return nil, err
		}
	}
	return d, nil
}

// StateProvider is the state key holding the provider a catalog database belongs to.
const StateProvider = "provider"

// Record is one line of a metadata pack.
type Record struct {
	Kind       core.MediaKind `json:"kind"`
	ID         string         `json:"id"`
	Deleted    bool           `json:"deleted,omitempty"`
	Popularity float64        `json:"popularity,omitempty"`
	Entity     *core.Entity   `json:"entity,omitempty"`
	// At is when the record last changed (unix seconds), set in deltas: ApplyDelta keeps it
	// and skips what the database already has.
	At int64 `json:"at,omitempty"`
}

// Put stores records (insert, update or delete) in one transaction.
func (d *DB) Put(ctx context.Context, recs []Record) error { return d.PutAt(ctx, recs, time.Now()) }

// PutAt stores records marking them seen at t (a metanode uses its own clock). A record
// whose data did not change keeps its updated_at, so delta packs only carry real changes.
// Deleted records leave a tombstone that delta packs publish.
func (d *DB) PutAt(ctx context.Context, recs []Record, at time.Time) error {
	return d.Tx(ctx, func(tx *sql.Tx) error {
		for _, r := range recs {
			if err := putRecord(ctx, tx, r, at); err != nil {
				return err
			}
		}
		return nil
	})
}

// putRecord stores one record (or removes it) marking it seen at t.
func putRecord(ctx context.Context, tx *sql.Tx, r Record, at time.Time) error {
	if r.Deleted || r.Entity == nil {
		return deleteEntity(ctx, tx, r.Kind, r.ID, at)
	}
	e := *r.Entity
	e.ID, e.ProfileID, e.RootID, e.Path, e.Monitored = 0, 0, 0, "", false
	b, err := json.Marshal(e)
	if err != nil {
		return err
	}
	var old string
	err = tx.QueryRowContext(ctx, `SELECT data_json FROM entities WHERE kind = ? AND id = ?`, r.Kind, r.ID).Scan(&old)
	if err == nil && old == string(b) {
		if _, err := tx.ExecContext(ctx, `UPDATE entities SET seen_at = ?, popularity = ? WHERE kind = ? AND id = ?`,
			at.Unix(), r.Popularity, r.Kind, r.ID); err != nil {
			return err
		}
		return nil
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO entities(kind, id, title, search_norm, year, popularity, data_json, updated_at, seen_at)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
				ON CONFLICT(kind, id) DO UPDATE SET title = excluded.title, search_norm = excluded.search_norm, year = excluded.year,
					popularity = excluded.popularity, data_json = excluded.data_json, updated_at = excluded.updated_at, seen_at = excluded.seen_at`,
		r.Kind, r.ID, e.Title, SearchTerms(e), e.Year, r.Popularity, string(b), at.Unix(), at.Unix()); err != nil {
		return fmt.Errorf("meta put %s/%s: %w", r.Kind, r.ID, err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM entity_ids WHERE kind = ? AND id = ?`, r.Kind, r.ID); err != nil {
		return err
	}
	for prov, pid := range e.IDs {
		if pid == "" {
			continue
		}
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO entity_ids(kind, provider, pid, id) VALUES (?, ?, ?, ?)`, r.Kind, prov, pid, r.ID); err != nil {
			return err
		}
	}
	_, err = tx.ExecContext(ctx, `DELETE FROM tombstones WHERE kind = ? AND id = ?`, r.Kind, r.ID)
	return err
}

func deleteEntity(ctx context.Context, tx *sql.Tx, kind core.MediaKind, id string, at time.Time) error {
	res, err := tx.ExecContext(ctx, `DELETE FROM entities WHERE kind = ? AND id = ?`, kind, id)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM entity_ids WHERE kind = ? AND id = ?`, kind, id); err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO tombstones(kind, id, deleted_at) VALUES (?, ?, ?)
		ON CONFLICT(kind, id) DO UPDATE SET deleted_at = excluded.deleted_at`, kind, id, at.Unix())
	return err
}

// Sweep deletes the entities of the kinds not seen since t (gone from a full dump) and
// returns how many were removed.
func (d *DB) Sweep(ctx context.Context, kinds []core.MediaKind, t time.Time) (int, error) {
	n := 0
	err := d.Tx(ctx, func(tx *sql.Tx) error {
		for _, k := range kinds {
			rows, err := tx.QueryContext(ctx, `SELECT id FROM entities WHERE kind = ? AND seen_at < ?`, k, t.Unix())
			if err != nil {
				return err
			}
			var ids []string
			for rows.Next() {
				var id string
				rows.Scan(&id)
				ids = append(ids, id)
			}
			rows.Close()
			for _, id := range ids {
				if err := deleteEntity(ctx, tx, k, id, t); err != nil {
					return err
				}
			}
			n += len(ids)
		}
		return nil
	})
	return n, err
}

// SearchTerms is what full-text search matches: the normalised titles and, for music and
// books, "artist title" / "author title" so "Artist - Album" queries find them.
func SearchTerms(e core.Entity) string {
	terms := media.AltTitles(e)
	for _, who := range []string{e.Extra["artist"], e.Extra["author"]} {
		if n := textnorm.Title(who); n != "" {
			terms = append(terms, n+" "+textnorm.Title(e.Title))
		}
	}
	return strings.Join(terms, " | ")
}

// The scratch space holds temporary values of a dump import (author names, IMDb episodes:
// millions of rows). It lives in its own file next to the database, deleted by
// ClearScratch, so an import does not leave gigabytes of free pages in the catalog.

func (d *DB) scratchDB() (*store.DB, error) {
	d.scratchMu.Lock()
	defer d.scratchMu.Unlock()
	if d.scratch != nil {
		return d.scratch, nil
	}
	sdb, err := store.Open(d.Path + ".scratch")
	if err != nil {
		return nil, err
	}
	if _, err := sdb.W.Exec(`CREATE TABLE IF NOT EXISTS scratch (key TEXT PRIMARY KEY, value TEXT NOT NULL) WITHOUT ROWID`); err != nil {
		sdb.Close()
		return nil, err
	}
	d.scratch = sdb
	return sdb, nil
}

// SetScratch stores temporary values of a dump import in batches.
func (d *DB) SetScratch(ctx context.Context, kv [][2]string) error {
	sdb, err := d.scratchDB()
	if err != nil {
		return err
	}
	return sdb.Tx(ctx, func(tx *sql.Tx) error {
		for _, p := range kv {
			if _, err := tx.ExecContext(ctx, `INSERT INTO scratch(key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, p[0], p[1]); err != nil {
				return err
			}
		}
		return nil
	})
}

// Scratch reads a temporary value ("" if missing).
func (d *DB) Scratch(ctx context.Context, key string) string {
	sdb, err := d.scratchDB()
	if err != nil {
		return ""
	}
	var v string
	sdb.W.QueryRowContext(ctx, `SELECT value FROM scratch WHERE key = ?`, key).Scan(&v)
	return v
}

// ScratchPrefix returns the scratch entries whose key starts with prefix, by key.
func (d *DB) ScratchPrefix(ctx context.Context, prefix string) ([][2]string, error) {
	sdb, err := d.scratchDB()
	if err != nil {
		return nil, err
	}
	rows, err := sdb.W.QueryContext(ctx, `SELECT key, value FROM scratch WHERE key >= ? AND key < ? ORDER BY key`, prefix, prefix+"\uffff")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out [][2]string
	for rows.Next() {
		var kv [2]string
		if err := rows.Scan(&kv[0], &kv[1]); err != nil {
			return nil, err
		}
		out = append(out, kv)
	}
	return out, rows.Err()
}

// ClearScratch deletes the scratch file.
func (d *DB) ClearScratch(ctx context.Context) error {
	d.scratchMu.Lock()
	defer d.scratchMu.Unlock()
	if d.scratch != nil {
		d.scratch.Close()
		d.scratch = nil
	}
	for _, suffix := range []string{"", "-wal", "-shm"} {
		if err := os.Remove(d.Path + ".scratch" + suffix); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

// State reads a bookkeeping value.
func (d *DB) State(ctx context.Context, key string) string {
	var v string
	d.R.QueryRowContext(ctx, `SELECT value FROM meta_state WHERE key = ?`, key).Scan(&v)
	return v
}

// SetState writes a bookkeeping value.
func (d *DB) SetState(ctx context.Context, key, value string) error {
	_, err := d.W.ExecContext(ctx, `INSERT INTO meta_state(key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value)
	return err
}

// Count returns the number of entities per kind.
// Has reports whether the database holds any title of kind (cheap: one index lookup).
func (d *DB) Has(ctx context.Context, kind core.MediaKind) bool {
	var one int
	return d.R.QueryRowContext(ctx, `SELECT 1 FROM entities WHERE kind = ? LIMIT 1`, kind).Scan(&one) == nil
}

func (d *DB) Count(ctx context.Context) map[core.MediaKind]int {
	out := map[core.MediaKind]int{}
	rows, err := d.R.QueryContext(ctx, `SELECT kind, count(*) FROM entities GROUP BY kind`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var k core.MediaKind
		var n int
		rows.Scan(&k, &n)
		out[k] = n
	}
	return out
}

// Since returns the records updated after t (for delta packs), oldest first, followed by
// the removals after t. A zero t (full pack) returns every entity and no removals.
func (d *DB) Since(ctx context.Context, t time.Time) ([]Record, error) {
	rows, err := d.R.QueryContext(ctx, `SELECT kind, id, popularity, data_json FROM entities WHERE updated_at > ? ORDER BY updated_at`, t.Unix())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Record
	for rows.Next() {
		var r Record
		var data string
		if err := rows.Scan(&r.Kind, &r.ID, &r.Popularity, &data); err != nil {
			return nil, err
		}
		var e core.Entity
		if err := json.Unmarshal([]byte(data), &e); err != nil {
			return nil, err
		}
		r.Entity = &e
		out = append(out, r)
	}
	if err := rows.Err(); err != nil || t.IsZero() {
		return out, err
	}
	tomb, err := d.R.QueryContext(ctx, `SELECT kind, id FROM tombstones WHERE deleted_at > ? ORDER BY deleted_at`, t.Unix())
	if err != nil {
		return nil, err
	}
	defer tomb.Close()
	for tomb.Next() {
		r := Record{Deleted: true}
		if err := tomb.Scan(&r.Kind, &r.ID); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, tomb.Err()
}

// EncodeRecords renders records as ndjson.
func EncodeRecords(recs []Record) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	for _, r := range recs {
		if err := enc.Encode(r); err != nil {
			return nil, err
		}
	}
	return buf.Bytes(), nil
}

// DecodeRecords reads ndjson records.
func DecodeRecords(ndjson []byte) ([]Record, error) {
	var out []Record
	sc := bufio.NewScanner(bytes.NewReader(ndjson))
	sc.Buffer(make([]byte, 4<<20), 4<<20)
	for sc.Scan() {
		var r Record
		if err := json.Unmarshal(sc.Bytes(), &r); err != nil {
			return nil, fmt.Errorf("metadata record: %w", err)
		}
		if !r.Kind.Valid() || r.ID == "" {
			return nil, fmt.Errorf("metadata record without kind or id")
		}
		out = append(out, r)
	}
	return out, sc.Err()
}

// --- core.MetadataProvider (read side) ---

var _ core.MetadataProvider = (*DB)(nil)

func (d *DB) Name() string            { return "meta-" + d.Provider }
func (d *DB) Kinds() []core.MediaKind { return d.Kinds_ }

// Lookup searches the local titles (FTS), best year match and popularity first. "tmdb:123"
// looks up by id; a title with a colon ("Alien: Romulus") is a title.
func (d *DB) Lookup(ctx context.Context, q core.Query) ([]core.Entity, error) {
	text := strings.TrimSpace(q.Text)
	if strings.HasPrefix(text, "tt") && !strings.Contains(text, " ") {
		text = "imdb:" + text
	}
	if prov, id, ok := strings.Cut(text, ":"); ok && id != "" && !strings.ContainsAny(prov, " \t") && !strings.ContainsAny(id, " \t") {
		var e *core.Entity
		var err error
		if prov == d.Provider {
			e, err = d.Get(ctx, q.Kind, id)
		} else {
			e, err = d.byCrossID(ctx, q.Kind, prov, id)
		}
		if errors.Is(err, core.ErrNotFound) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		e.Children = nil
		return []core.Entity{*e}, nil
	}
	norm := textnorm.Title(text)
	fts := textnorm.FTSPrefixQuery(norm)
	if fts == "" {
		return nil, nil
	}
	// The most popular candidates, then the best matches of them first: an exact title is
	// not left out by more popular titles that only contain its words. A series' episodes
	// are left out of the JSON (lookups list top-level entities only): decoding them all
	// made every search of a big catalog slow.
	rows, err := d.R.QueryContext(ctx, `SELECT json_remove(e.data_json, '$.Children') FROM entities_fts f JOIN entities e ON e.rowid = f.rowid
		WHERE entities_fts MATCH ? AND e.kind = ?
		ORDER BY (CASE WHEN ? > 0 AND abs(e.year - ?) <= 1 THEN 0 ELSE 1 END), e.popularity DESC LIMIT ?`, fts, q.Kind, q.Year, q.Year, lookupCandidates)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []core.Entity
	for rows.Next() {
		var data string
		if err := rows.Scan(&data); err != nil {
			return nil, err
		}
		var e core.Entity
		if err := json.Unmarshal([]byte(data), &e); err != nil {
			return nil, err
		}
		e.Children = nil
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	scores := make(map[*core.Entity]int, len(out))
	for i := range out {
		scores[&out[i]] = EntityMatch(norm, q.Year, out[i])
	}
	idx := make([]int, len(out))
	for i := range idx {
		idx[i] = i
	}
	sort.SliceStable(idx, func(a, b int) bool { return scores[&out[idx[a]]] > scores[&out[idx[b]]] })
	sorted := make([]core.Entity, 0, min(len(out), lookupResults))
	for _, i := range idx {
		if len(sorted) == lookupResults {
			break
		}
		sorted = append(sorted, out[i])
	}
	return sorted, nil
}

// How many candidates a text lookup reads, and how many of the best it returns.
const (
	lookupCandidates = 60
	lookupResults    = 20
)

// EntityMatch scores how well an entity matches a normalised query (textnorm.Title) and a
// year (0 = none): textnorm.MatchScore over its title, translated, original and alternative
// titles, plus the year when it is the one asked for, minus it when it is far from it.
func EntityMatch(normQuery string, year int, e core.Entity) int {
	titles := []string{textnorm.Title(e.Title)}
	for _, k := range []string{"local_title", "original_title", "name_title"} {
		if t := e.Extra[k]; t != "" {
			titles = append(titles, textnorm.Title(t))
		}
	}
	for _, t := range strings.Split(e.Extra["alt_titles"], "|") {
		if t != "" {
			titles = append(titles, textnorm.Title(t))
		}
	}
	score := textnorm.MatchScore(normQuery, titles...)
	if year > 0 && e.Year > 0 {
		switch d := e.Year - year; {
		case d == 0:
			score += 30
		case d >= -1 && d <= 1:
			score += 15
		default:
			score -= 40
		}
	}
	return score
}

// Get returns one entity (with its children for series).
func (d *DB) Get(ctx context.Context, kind core.MediaKind, id string) (*core.Entity, error) {
	var data string
	err := d.R.QueryRowContext(ctx, `SELECT data_json FROM entities WHERE kind = ? AND id = ?`, kind, id).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		// Another provider's id ("tt0137523" in meta-tmdb): resolve through the cross ids.
		err = d.R.QueryRowContext(ctx, `SELECT e.data_json FROM entity_ids x JOIN entities e ON e.kind = x.kind AND e.id = x.id
			WHERE x.kind = ? AND x.pid = ? AND x.provider != ? LIMIT 1`, kind, id, d.Provider).Scan(&data)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("%s %s/%s: %w", d.Name(), kind, id, core.ErrNotFound)
	}
	if err != nil {
		return nil, err
	}
	var e core.Entity
	if err := json.Unmarshal([]byte(data), &e); err != nil {
		return nil, err
	}
	return &e, nil
}

func (d *DB) byCrossID(ctx context.Context, kind core.MediaKind, prov, pid string) (*core.Entity, error) {
	var id string
	err := d.R.QueryRowContext(ctx, `SELECT id FROM entity_ids WHERE kind = ? AND provider = ? AND pid = ? LIMIT 1`, kind, prov, pid).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, core.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return d.Get(ctx, kind, id)
}

// Popularity returns the stored popularity of an entity (0 if unknown).
func (d *DB) Popularity(ctx context.Context, kind core.MediaKind, id string) float64 {
	var p float64
	d.R.QueryRowContext(ctx, `SELECT popularity FROM entities WHERE kind = ? AND id = ?`, kind, id).Scan(&p)
	return p
}
