package metadb

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"time"

	"github.com/macklus/arrgo/internal/core"
)

// deltaBatch is how many delta records ApplyDelta writes per transaction.
const deltaBatch = 500

// maxDeltaLine is the longest delta record read (a long series with all its episodes).
const maxDeltaLine = 256 << 20

// WriteDelta writes, as ndjson, every record changed after since and every removal after it,
// each with its time (At). It streams: memory stays small with any number of changes.
func (d *DB) WriteDelta(ctx context.Context, w io.Writer, since int64) (int, error) {
	enc := json.NewEncoder(w)
	n := 0
	rows, err := d.R.QueryContext(ctx, `SELECT kind, id, popularity, data_json, updated_at FROM entities WHERE updated_at > ? ORDER BY updated_at`, since)
	if err != nil {
		return 0, err
	}
	for rows.Next() {
		var r Record
		var data string
		if err := rows.Scan(&r.Kind, &r.ID, &r.Popularity, &data, &r.At); err != nil {
			rows.Close()
			return n, err
		}
		var e core.Entity
		if err := json.Unmarshal([]byte(data), &e); err != nil {
			rows.Close()
			return n, err
		}
		r.Entity = &e
		if err := enc.Encode(r); err != nil {
			rows.Close()
			return n, err
		}
		n++
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return n, err
	}
	tomb, err := d.R.QueryContext(ctx, `SELECT kind, id, deleted_at FROM tombstones WHERE deleted_at > ? ORDER BY deleted_at`, since)
	if err != nil {
		return n, err
	}
	defer tomb.Close()
	for tomb.Next() {
		r := Record{Deleted: true}
		if err := tomb.Scan(&r.Kind, &r.ID, &r.At); err != nil {
			return n, err
		}
		if err := enc.Encode(r); err != nil {
			return n, err
		}
		n++
	}
	return n, tomb.Err()
}

// ApplyDelta stores the ndjson records of a delta that changed after `after` (unix seconds),
// keeping their own times, in small transactions. It returns how many it stored; progress,
// when set, is told after each transaction.
func (d *DB) ApplyDelta(ctx context.Context, r io.Reader, after int64, progress func(applied int)) (int, error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1<<20), maxDeltaLine)
	var batch []Record
	n := 0
	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		err := d.Tx(ctx, func(tx *sql.Tx) error {
			for _, rec := range batch {
				if err := putRecord(ctx, tx, rec, time.Unix(rec.At, 0)); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
		n += len(batch)
		batch = batch[:0]
		if progress != nil {
			progress(n)
		}
		return nil
	}
	for sc.Scan() {
		if err := ctx.Err(); err != nil {
			return n, err
		}
		var rec Record
		if err := json.Unmarshal(sc.Bytes(), &rec); err != nil {
			return n, fmt.Errorf("delta record: %w", err)
		}
		if !rec.Kind.Valid() || rec.ID == "" {
			return n, fmt.Errorf("delta record without kind or id")
		}
		if rec.At <= after {
			continue // the database already has it
		}
		batch = append(batch, rec)
		if len(batch) >= deltaBatch {
			if err := flush(); err != nil {
				return n, err
			}
		}
	}
	if err := sc.Err(); err != nil {
		return n, err
	}
	return n, flush()
}

// States returns every bookkeeping value.
func (d *DB) States(ctx context.Context) (map[string]string, error) {
	rows, err := d.R.QueryContext(ctx, `SELECT key, value FROM meta_state`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		out[k] = v
	}
	return out, rows.Err()
}

// SetStates writes several bookkeeping values in one transaction.
func (d *DB) SetStates(ctx context.Context, kv map[string]string) error {
	return d.Tx(ctx, func(tx *sql.Tx) error {
		for k, v := range kv {
			if _, err := tx.ExecContext(ctx, `INSERT INTO meta_state(key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, k, v); err != nil {
				return err
			}
		}
		return nil
	})
}
