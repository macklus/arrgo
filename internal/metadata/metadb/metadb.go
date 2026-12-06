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
	"strings"
	"time"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/media"
	"github.com/macklus/arrgo/internal/store"
	"github.com/macklus/arrgo/internal/textnorm"
)

// DB is one meta-<provider>.db.
type DB struct {
	*store.DB
	Provider string // tmdb, musicbrainz, openlibrary
	Kinds_   []core.MediaKind
}

// Open opens (and migrates) a meta database.
func Open(ctx context.Context, path, provider string, kinds []core.MediaKind) (*DB, error) {
	db, err := store.OpenMigrated(ctx, path, "meta")
	if err != nil {
		return nil, err
	}
	return &DB{DB: db, Provider: provider, Kinds_: kinds}, nil
}

// Record is one line of a metadata pack.
type Record struct {
	Kind       core.MediaKind `json:"kind"`
	ID         string         `json:"id"`
	Deleted    bool           `json:"deleted,omitempty"`
	Popularity float64        `json:"popularity,omitempty"`
	Entity     *core.Entity   `json:"entity,omitempty"`
}

// Put stores records (insert, update or delete) in one transaction.
func (d *DB) Put(ctx context.Context, recs []Record) error { return d.PutAt(ctx, recs, time.Now()) }

// PutAt stores records marking them updated at t (a metanode uses its own clock).
func (d *DB) PutAt(ctx context.Context, recs []Record, at time.Time) error {
	return d.Tx(ctx, func(tx *sql.Tx) error {
		for _, r := range recs {
			if r.Deleted || r.Entity == nil {
				if _, err := tx.ExecContext(ctx, `DELETE FROM entities WHERE kind = ? AND id = ?`, r.Kind, r.ID); err != nil {
					return err
				}
				continue
			}
			e := *r.Entity
			e.ID, e.ProfileID, e.RootID, e.Path, e.Monitored = 0, 0, 0, "", false
			b, err := json.Marshal(e)
			if err != nil {
				return err
			}
			search := strings.Join(media.AltTitles(e), " | ")
			if _, err := tx.ExecContext(ctx, `INSERT INTO entities(kind, id, title, search_norm, year, popularity, data_json, updated_at)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?)
				ON CONFLICT(kind, id) DO UPDATE SET title = excluded.title, search_norm = excluded.search_norm, year = excluded.year,
					popularity = excluded.popularity, data_json = excluded.data_json, updated_at = excluded.updated_at`,
				r.Kind, r.ID, e.Title, search, e.Year, r.Popularity, string(b), at.Unix()); err != nil {
				return fmt.Errorf("meta put %s/%s: %w", r.Kind, r.ID, err)
			}
		}
		return nil
	})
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

// Since returns the records updated after t (for delta packs), oldest first.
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
	return out, rows.Err()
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
// looks up by id.
func (d *DB) Lookup(ctx context.Context, q core.Query) ([]core.Entity, error) {
	text := strings.TrimSpace(q.Text)
	if prov, id, ok := strings.Cut(text, ":"); ok && prov == d.Provider {
		e, err := d.Get(ctx, q.Kind, id)
		if err != nil {
			return nil, err
		}
		return []core.Entity{*e}, nil
	}
	fts := textnorm.FTSQuery(textnorm.Title(text))
	if fts == "" {
		return nil, nil
	}
	rows, err := d.R.QueryContext(ctx, `SELECT e.data_json FROM entities_fts f JOIN entities e ON e.rowid = f.rowid
		WHERE entities_fts MATCH ? AND e.kind = ?
		ORDER BY (CASE WHEN ? > 0 AND abs(e.year - ?) <= 1 THEN 0 ELSE 1 END), e.popularity DESC LIMIT 20`, fts, q.Kind, q.Year, q.Year)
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
		e.Children = nil // lookups list top-level entities only
		out = append(out, e)
	}
	return out, rows.Err()
}

// Get returns one entity (with its children for series).
func (d *DB) Get(ctx context.Context, kind core.MediaKind, id string) (*core.Entity, error) {
	var data string
	err := d.R.QueryRowContext(ctx, `SELECT data_json FROM entities WHERE kind = ? AND id = ?`, kind, id).Scan(&data)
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
