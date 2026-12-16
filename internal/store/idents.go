package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/macklus/arrgo/internal/core"
)

// Identification statuses.
const (
	IdentMatched = "matched"
	IdentNone    = "none"
)

// Ident is what a subject (the title of some indexed releases) was identified as.
type Ident struct {
	Subject string
	Kind    core.MediaKind // kind of what was found
	Status  string         // IdentMatched or IdentNone
	Key     string         // "<provider>:<id>" to add it by
	IDs     map[string]string
	Title   string
	Year    int
	Poster  string
	Via     string // "local" (catalogs) or "live" (provider APIs)
	Live    bool   // the live providers were asked too
	At      time.Time
}

// BackfillSubjects computes the subject of up to limit items stored before subjects
// existed. It returns how many it updated (0 = none left).
func (x Index) BackfillSubjects(ctx context.Context, limit int) (int, error) {
	its, err := x.query(ctx, `SELECT `+itemCols+` FROM items WHERE subject = '' LIMIT ?`, max(limit, 1))
	if err != nil || len(its) == 0 {
		return 0, err
	}
	err = x.Tx(ctx, func(tx *sql.Tx) error {
		stmt, err := tx.PrepareContext(ctx, `UPDATE items SET subject = ? WHERE id = ?`)
		if err != nil {
			return err
		}
		defer stmt.Close()
		for _, it := range its {
			if _, err := stmt.ExecContext(ctx, subjectCol(it.Parsed), it.ID); err != nil {
				return err
			}
		}
		return nil
	})
	return len(its), err
}

// PendingSubjects returns one item (the newest) for each of up to limit subjects not
// identified yet, newest subjects first.
func (x Index) PendingSubjects(ctx context.Context, limit int) ([]IndexedItem, error) {
	return x.query(ctx, `SELECT `+itemCols+` FROM items WHERE id IN (
		SELECT max(id) FROM items WHERE subject NOT IN ('', '-')
			AND NOT EXISTS (SELECT 1 FROM idents i WHERE i.subject = items.subject)
		GROUP BY subject ORDER BY max(id) DESC LIMIT ?)`, max(limit, 1))
}

// LivePending returns one item for each of up to limit subjects that the local catalogs did
// not identify and the live providers were not asked about yet, oldest checks first.
func (x Index) LivePending(ctx context.Context, limit int) ([]IndexedItem, error) {
	return x.query(ctx, `SELECT `+itemCols+` FROM items WHERE id IN (
		SELECT (SELECT max(it.id) FROM items it WHERE it.subject = i.subject) FROM idents i
		WHERE i.status = 'none' AND i.live = 0 ORDER BY i.checked_at LIMIT ?)`, max(limit, 1))
}

// SaveIdents stores identifications (replacing earlier ones of the same subjects) and the
// provider ids of the matched ones.
func (x Index) SaveIdents(ctx context.Context, ids []Ident) error {
	if len(ids) == 0 {
		return nil
	}
	return x.Tx(ctx, func(tx *sql.Tx) error {
		up, err := tx.PrepareContext(ctx, `INSERT INTO idents(subject, kind, status, pkey, ids_json, title, year, poster, via, live, checked_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(subject) DO UPDATE SET kind = excluded.kind, status = excluded.status, pkey = excluded.pkey,
				ids_json = excluded.ids_json, title = excluded.title, year = excluded.year, poster = excluded.poster,
				via = excluded.via, live = excluded.live, checked_at = excluded.checked_at`)
		if err != nil {
			return err
		}
		defer up.Close()
		for _, id := range ids {
			at := id.At
			if at.IsZero() {
				at = time.Now()
			}
			if _, err := up.ExecContext(ctx, id.Subject, id.Kind, id.Status, id.Key, jsonOf(id.IDs), id.Title, id.Year,
				id.Poster, id.Via, id.Live, at.Unix()); err != nil {
				return fmt.Errorf("save identification %s: %w", id.Subject, err)
			}
			if _, err := tx.ExecContext(ctx, `DELETE FROM ident_ids WHERE subject = ?`, id.Subject); err != nil {
				return err
			}
			if id.Status != IdentMatched {
				continue
			}
			for _, kv := range idPairs(id) {
				if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO ident_ids(subject, provider, pid) VALUES (?, ?, ?)`,
					id.Subject, kv[0], kv[1]); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

// idPairs lists the (provider, id) pairs of an identification: its ids and its key.
func idPairs(id Ident) [][2]string {
	seen := map[[2]string]bool{}
	var out [][2]string
	add := func(p, v string) {
		k := [2]string{p, v}
		if p != "" && v != "" && !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	for p, v := range id.IDs {
		add(p, v)
	}
	if p, v, ok := strings.Cut(id.Key, ":"); ok {
		add(p, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i][0]+out[i][1] < out[j][0]+out[j][1] })
	return out
}

// ExpireIdents forgets "none" identifications checked before t: they are tried again
// (the catalogs grow).
func (x Index) ExpireIdents(ctx context.Context, t time.Time) (int64, error) {
	res, err := x.W.ExecContext(ctx, `DELETE FROM idents WHERE status = 'none' AND checked_at < ?`, t.Unix())
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

const identCols = `subject, kind, status, pkey, ids_json, title, year, poster, via, live, checked_at`

func scanIdent(sc interface{ Scan(...any) error }) (Ident, error) {
	var id Ident
	var ids string
	var at int64
	err := sc.Scan(&id.Subject, &id.Kind, &id.Status, &id.Key, &ids, &id.Title, &id.Year, &id.Poster, &id.Via, &id.Live, &at)
	if err != nil {
		return id, err
	}
	_ = json.Unmarshal([]byte(ids), &id.IDs)
	id.At = time.Unix(at, 0)
	return id, nil
}

// Idents returns the identifications of the given subjects, by subject.
func (x Index) Idents(ctx context.Context, subjects []string) (map[string]Ident, error) {
	out := map[string]Ident{}
	uniq := map[string]bool{}
	var list []any
	for _, s := range subjects {
		if s != "" && s != "-" && !uniq[s] {
			uniq[s] = true
			list = append(list, s)
		}
	}
	if len(list) == 0 {
		return out, nil
	}
	rows, err := x.R.QueryContext(ctx, `SELECT `+identCols+` FROM idents WHERE subject IN (`+
		strings.TrimSuffix(strings.Repeat("?,", len(list)), ",")+`)`, list...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		id, err := scanIdent(rows)
		if err != nil {
			return nil, err
		}
		out[id.Subject] = id
	}
	return out, rows.Err()
}

// ByIdents returns the items identified as a title of the kind with one of the provider ids
// (whatever title the releases carry), newest first.
func (x Index) ByIdents(ctx context.Context, kind core.MediaKind, ids map[string]string) ([]IndexedItem, error) {
	var conds []string
	args := []any{kind}
	keys := make([]string, 0, len(ids))
	for p := range ids {
		keys = append(keys, p)
	}
	sort.Strings(keys)
	for _, p := range keys {
		if ids[p] == "" {
			continue
		}
		conds = append(conds, `(x.provider = ? AND x.pid = ?)`)
		args = append(args, p, ids[p])
	}
	if len(conds) == 0 {
		return nil, nil
	}
	return x.query(ctx, `SELECT `+itemCols+` FROM items WHERE subject IN (
		SELECT x.subject FROM ident_ids x JOIN idents i ON i.subject = x.subject
		WHERE i.status = 'matched' AND i.kind = ? AND (`+strings.Join(conds, " OR ")+`))
		ORDER BY published_at DESC LIMIT 2000`, args...)
}

// IdentStats summarises the identification of the index.
type IdentStats struct {
	Items      int // items with something to identify
	Identified int // of them, identified
	Pending    int // titles waiting for their first check
	Titles     int // titles identified
}

// IdentStats counts identified items and titles.
func (x Index) IdentStats(ctx context.Context) (IdentStats, error) {
	var s IdentStats
	err := x.R.QueryRowContext(ctx, `SELECT
		(SELECT count(*) FROM items WHERE subject NOT IN ('', '-')),
		(SELECT count(*) FROM items WHERE subject IN (SELECT subject FROM idents WHERE status = 'matched')),
		(SELECT count(DISTINCT subject) FROM items WHERE subject NOT IN ('', '-')
			AND NOT EXISTS (SELECT 1 FROM idents i WHERE i.subject = items.subject)),
		(SELECT count(*) FROM idents WHERE status = 'matched')`).Scan(&s.Items, &s.Identified, &s.Pending, &s.Titles)
	return s, err
}
