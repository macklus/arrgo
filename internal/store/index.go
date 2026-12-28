package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/kit/textnorm"
)

// Index is the repository over index.db. It implements core.IndexRepo.
type Index struct{ *DB }

var _ core.IndexRepo = Index{}

// itemExtra holds the parsed fields without their own column.
type itemExtra struct {
	Episodes   []int    `json:"episodes,omitempty"`
	FullSeason bool     `json:"full_season,omitempty"`
	AirDate    string   `json:"air_date,omitempty"`
	Absolute   int      `json:"absolute,omitempty"`
	Artist     string   `json:"artist,omitempty"`
	Author     string   `json:"author,omitempty"`
	Platform   string   `json:"platform,omitempty"`
	ParsedName string   `json:"parsed_title,omitempty"`
	AltTitles  []string `json:"alt_titles,omitempty"`
}

// Subject is what identifies the title of a parsed release, whatever its quality, episode or
// group: kind, normalised title, year, artist or author, platform. "" = nothing to identify.
func Subject(p core.Parsed) string {
	t := textnorm.Title(p.Title)
	if t == "" || !p.Kind.Valid() {
		return ""
	}
	return string(p.Kind) + "|" + t + "|" + strconv.Itoa(p.Year) + "|" + textnorm.Title(p.Artist+" "+p.Author) + "|" + p.Platform
}

// subjectCol is the stored form of Subject: "-" marks a computed empty one.
func subjectCol(p core.Parsed) string {
	if s := Subject(p); s != "" {
		return s
	}
	return "-"
}

const batchSize = 1000

// UpsertParsed stores items with the given parser version, in batches of ~1000 per transaction.
// Existing (source_id, guid) rows are refreshed (seeders, size) but keep their id and seen_at;
// rows where nothing changed are not written at all, so a poll that brings nothing new does
// not write to the disk. It returns the indexes in items of the rows that were not stored yet.
func (x Index) UpsertParsed(ctx context.Context, items []core.Item, parsedVer int) (fresh []int, err error) {
	for start := 0; start < len(items); start += batchSize {
		end := min(start+batchSize, len(items))
		err := x.Tx(ctx, func(tx *sql.Tx) error {
			exists, err := tx.PrepareContext(ctx, `SELECT 1 FROM items WHERE source_id = ? AND guid = ?`)
			if err != nil {
				return err
			}
			defer exists.Close()
			stmt, err := tx.PrepareContext(ctx, `INSERT INTO items(source_id, guid, title, title_norm, size, published_at, source_ref,
				kind, year, season, episode, quality, codec, lang, grp, parsed_ver, seeders, info_url, proper, extra_json, audio, subs, subject, seen_at)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, unixepoch())
				ON CONFLICT(source_id, guid) DO UPDATE SET title = excluded.title, title_norm = excluded.title_norm,
					size = excluded.size, source_ref = excluded.source_ref, kind = excluded.kind, year = excluded.year,
					season = excluded.season, episode = excluded.episode, quality = excluded.quality, codec = excluded.codec,
					lang = excluded.lang, grp = excluded.grp, parsed_ver = excluded.parsed_ver, seeders = excluded.seeders,
					info_url = excluded.info_url, proper = excluded.proper, extra_json = excluded.extra_json,
					audio = excluded.audio, subs = excluded.subs, subject = excluded.subject
				WHERE items.title IS NOT excluded.title OR items.size IS NOT excluded.size
					OR items.source_ref IS NOT excluded.source_ref OR items.seeders IS NOT excluded.seeders
					OR items.parsed_ver IS NOT excluded.parsed_ver OR items.kind IS NOT excluded.kind
					OR items.subject IS NOT excluded.subject OR items.info_url IS NOT excluded.info_url`)
			if err != nil {
				return err
			}
			defer stmt.Close()
			for i, it := range items[start:end] {
				var one int
				switch err := exists.QueryRowContext(ctx, it.SourceID, it.GUID).Scan(&one); {
				case errors.Is(err, sql.ErrNoRows):
					fresh = append(fresh, start+i)
				case err != nil:
					return err
				}
				p := it.Parsed
				ex, _ := json.Marshal(itemExtra{Episodes: p.Episodes, FullSeason: p.FullSeason, AirDate: p.AirDate,
					Absolute: p.Absolute, Artist: p.Artist, Author: p.Author, Platform: p.Platform, ParsedName: p.Title, AltTitles: p.AltTitles})
				var pub int64
				if !it.PublishedAt.IsZero() {
					pub = it.PublishedAt.Unix()
				}
				if _, err := stmt.ExecContext(ctx, it.SourceID, it.GUID, it.Title, textnorm.Title(p.Title), it.Size, pub, string(it.Ref),
					string(p.Kind), p.Year, p.Season, p.Episode, p.Quality, p.Codec, p.Lang, p.Group, parsedVer,
					it.Seeders, it.InfoURL, p.Proper, string(ex), p.Audio, p.Subs, subjectCol(p)); err != nil {
					return fmt.Errorf("upsert item %s: %w", it.GUID, err)
				}
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return fresh, nil
}

// Upsert implements core.IndexRepo with parser version 0 (callers that parse use UpsertParsed).
func (x Index) Upsert(ctx context.Context, items []core.Item) error {
	_, err := x.UpsertParsed(ctx, items, 0)
	return err
}

const itemCols = `id, source_id, guid, title, coalesce(size, 0), coalesce(published_at, 0), source_ref, coalesce(kind, ''),
	coalesce(year, 0), coalesce(season, 0), coalesce(episode, 0), coalesce(quality, ''), coalesce(codec, ''), coalesce(lang, ''),
	coalesce(grp, ''), seeders, info_url, proper, extra_json, seen_at, audio, subs, subject`

// IndexedItem is an item plus the time arrgo first saw it.
type IndexedItem struct {
	core.Item
	SeenAt  time.Time
	Subject string // see Subject; "" or "-" = nothing to identify
}

func scanItem(sc interface{ Scan(...any) error }) (IndexedItem, error) {
	var it IndexedItem
	var pub, seen int64
	var ex string
	p := &it.Parsed
	err := sc.Scan(&it.ID, &it.SourceID, &it.GUID, &it.Title, &it.Size, &pub, &it.Ref, &p.Kind, &p.Year, &p.Season, &p.Episode,
		&p.Quality, &p.Codec, &p.Lang, &p.Group, &it.Seeders, &it.InfoURL, &p.Proper, &ex, &seen, &p.Audio, &p.Subs, &it.Subject)
	if err != nil {
		return it, err
	}
	if pub > 0 {
		it.PublishedAt = time.Unix(pub, 0)
	}
	it.SeenAt = time.Unix(seen, 0)
	var e itemExtra
	_ = json.Unmarshal([]byte(ex), &e)
	p.Episodes, p.FullSeason, p.AirDate, p.Absolute, p.Artist, p.Author, p.Platform, p.Title = e.Episodes, e.FullSeason, e.AirDate, e.Absolute, e.Artist, e.Author, e.Platform, e.ParsedName
	p.AltTitles = e.AltTitles
	return it, nil
}

func (x Index) query(ctx context.Context, q string, args ...any) ([]IndexedItem, error) {
	rows, err := x.R.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []IndexedItem
	for rows.Next() {
		it, err := scanItem(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// ByTitles returns the items of a kind whose parsed title is one of the normalised titles.
// season > 0 restricts to that season.
func (x Index) ByTitles(ctx context.Context, kind core.MediaKind, titles []string, season int) ([]IndexedItem, error) {
	if len(titles) == 0 {
		return nil, nil
	}
	q := `SELECT ` + itemCols + ` FROM items WHERE kind = ? AND title_norm IN (` + strings.TrimSuffix(strings.Repeat("?,", len(titles)), ",") + `)`
	args := []any{kind}
	for _, t := range titles {
		args = append(args, t)
	}
	if season > 0 {
		q += ` AND season = ?`
		args = append(args, season)
	}
	q += ` ORDER BY published_at DESC LIMIT 2000`
	return x.query(ctx, q, args...)
}

// Search runs a full-text search over item titles (manual search).
func (x Index) Search(ctx context.Context, text string, limit int) ([]IndexedItem, error) {
	fts := textnorm.FTSQuery(textnorm.Title(text))
	if fts == "" {
		return nil, nil
	}
	return x.query(ctx, `SELECT `+itemCols+` FROM items WHERE id IN (SELECT rowid FROM items_fts WHERE items_fts MATCH ?)
		ORDER BY published_at DESC LIMIT ?`, fts, max(limit, 1))
}

// Item returns one item by row id.
func (x Index) Item(ctx context.Context, id int64) (IndexedItem, error) {
	it, err := scanItem(x.R.QueryRowContext(ctx, `SELECT `+itemCols+` FROM items WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return it, core.ErrNotFound
	}
	return it, err
}

// Recent lists the newest items (optionally of one source).
func (x Index) Recent(ctx context.Context, sourceID int64, limit int) ([]IndexedItem, error) {
	if sourceID > 0 {
		return x.query(ctx, `SELECT `+itemCols+` FROM items WHERE source_id = ? ORDER BY id DESC LIMIT ?`, sourceID, max(limit, 1))
	}
	return x.query(ctx, `SELECT `+itemCols+` FROM items ORDER BY id DESC LIMIT ?`, max(limit, 1))
}

// Find implements core.IndexRepo: items of the query kind whose title matches q.Text.
func (x Index) Find(ctx context.Context, q core.Query) ([]core.Item, error) {
	its, err := x.ByTitles(ctx, q.Kind, []string{textnorm.Title(q.Text)}, q.Season)
	if err != nil {
		return nil, err
	}
	out := make([]core.Item, 0, len(its))
	for _, it := range its {
		out = append(out, it.Item)
	}
	return out, nil
}

// Cursor implements core.IndexRepo.
func (x Index) Cursor(ctx context.Context, sourceID int64) (string, error) {
	var c sql.NullString
	err := x.R.QueryRowContext(ctx, `SELECT cursor FROM source_cursors WHERE source_id = ?`, sourceID).Scan(&c)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return c.String, err
}

// SetCursor implements core.IndexRepo. An unchanged cursor is not written.
func (x Index) SetCursor(ctx context.Context, sourceID int64, cursor string) error {
	_, err := x.W.ExecContext(ctx, `INSERT INTO source_cursors(source_id, cursor, last_poll_at) VALUES (?, ?, unixepoch())
		ON CONFLICT(source_id) DO UPDATE SET cursor = excluded.cursor, last_poll_at = excluded.last_poll_at
		WHERE source_cursors.cursor IS NOT excluded.cursor`, sourceID, cursor)
	return err
}

// MarkSourceStale makes every item of a source due for parsing again (its settings that
// change the parse, like its language, changed).
func (x Index) MarkSourceStale(ctx context.Context, sourceID int64) error {
	_, err := x.W.ExecContext(ctx, `UPDATE items SET parsed_ver = 0 WHERE source_id = ?`, sourceID)
	return err
}

// Stale returns up to limit items parsed with an older parser version.
func (x Index) Stale(ctx context.Context, parsedVer, limit int) ([]IndexedItem, error) {
	return x.query(ctx, `SELECT `+itemCols+` FROM items WHERE parsed_ver < ? LIMIT ?`, parsedVer, limit)
}

// CountBySource returns the number of items per source id.
func (x Index) CountBySource(ctx context.Context) map[int64]int {
	out := map[int64]int{}
	rows, err := x.R.QueryContext(ctx, `SELECT source_id, count(*) FROM items GROUP BY source_id`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var n int
		rows.Scan(&id, &n)
		out[id] = n
	}
	return out
}

// Purge deletes items first seen before cutoff whose normalised title is not in keep and
// that are not identified as one of keepIDs ("<provider>:<id>": releases of a library item
// under another title). Identifications left without items go too.
func (x Index) Purge(ctx context.Context, cutoff time.Time, keep, keepIDs []string) (int64, error) {
	// The lists go to temporary tables: a large library would pass SQLite's limit of
	// variables in one statement.
	conn, err := x.W.Conn(ctx)
	if err != nil {
		return 0, err
	}
	defer conn.Close()
	defer conn.ExecContext(context.WithoutCancel(ctx), `DROP TABLE IF EXISTS temp.purge_keep; DROP TABLE IF EXISTS temp.purge_ids`)
	for _, q := range []string{
		`DROP TABLE IF EXISTS temp.purge_keep`, `DROP TABLE IF EXISTS temp.purge_ids`,
		`CREATE TEMP TABLE purge_keep (v TEXT PRIMARY KEY) WITHOUT ROWID`,
		`CREATE TEMP TABLE purge_ids (v TEXT PRIMARY KEY) WITHOUT ROWID`,
	} {
		if _, err := conn.ExecContext(ctx, q); err != nil {
			return 0, err
		}
	}
	fill := func(table string, vals []string) error {
		for len(vals) > 0 {
			n := min(len(vals), 500)
			args := make([]any, n)
			for i, v := range vals[:n] {
				args[i] = v
			}
			q := `INSERT OR IGNORE INTO ` + table + ` (v) VALUES ` + strings.TrimSuffix(strings.Repeat("(?),", n), ",")
			if _, err := conn.ExecContext(ctx, q, args...); err != nil {
				return err
			}
			vals = vals[n:]
		}
		return nil
	}
	if err := fill("temp.purge_keep", keep); err != nil {
		return 0, err
	}
	if err := fill("temp.purge_ids", keepIDs); err != nil {
		return 0, err
	}
	res, err := conn.ExecContext(ctx, `DELETE FROM items WHERE seen_at < ?
		AND title_norm NOT IN (SELECT v FROM temp.purge_keep)
		AND subject NOT IN (SELECT subject FROM ident_ids WHERE provider || ':' || pid IN (SELECT v FROM temp.purge_ids))`,
		cutoff.Unix())
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return n, err
	}
	for _, q := range []string{
		`DELETE FROM idents WHERE NOT EXISTS (SELECT 1 FROM items WHERE items.subject = idents.subject)`,
		`DELETE FROM ident_ids WHERE NOT EXISTS (SELECT 1 FROM idents WHERE idents.subject = ident_ids.subject)`,
	} {
		if _, err := conn.ExecContext(ctx, q); err != nil { // the writer's only connection: conn
			return n, err
		}
	}
	return n, nil
}

// DeleteSource removes the items and cursor of a source.
func (x Index) DeleteSource(ctx context.Context, sourceID int64) error {
	if _, err := x.W.ExecContext(ctx, `DELETE FROM items WHERE source_id = ?`, sourceID); err != nil {
		return err
	}
	_, err := x.W.ExecContext(ctx, `DELETE FROM source_cursors WHERE source_id = ?`, sourceID)
	return err
}

// BySource returns every item of a source, oldest first.
func (x Index) BySource(ctx context.Context, sourceID int64) ([]IndexedItem, error) {
	return x.query(ctx, `SELECT `+itemCols+` FROM items WHERE source_id = ? ORDER BY id`, sourceID)
}

// ItemFilter narrows Browse. Zero values mean "any".
type ItemFilter struct {
	SourceID int64
	Kind     core.MediaKind
	Text     string // full-text over titles
	// Exact values of the parsed columns (as Facets returns them).
	Quality, Codec, Audio, Lang, Subs string
	// Identified: "yes" only items identified in the metadata providers, "no" the others.
	Identified string
	// InLibrary: "yes" only items identified as a title of the library, "no" the others.
	// Library holds the keys of the library titles (LibraryKey).
	InLibrary string
	Library   []string
	Limit     int
	Offset    int
}

// facetCols are the item columns the Available page filters on.
var facetCols = []string{"quality", "codec", "audio", "lang", "subs"}

// Facets returns the distinct values of the filterable columns, most common first.
func (x Index) Facets(ctx context.Context) (map[string][]string, error) {
	out := map[string][]string{}
	for _, col := range facetCols {
		rows, err := x.R.QueryContext(ctx, `SELECT coalesce(`+col+`, '') AS v FROM items GROUP BY v ORDER BY count(*) DESC LIMIT 60`)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var v string
			if err := rows.Scan(&v); err != nil {
				rows.Close()
				return nil, err
			}
			if v != "" {
				out[col] = append(out[col], v)
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// Browse lists items, newest first (by arrival), for the Available page.
func (x Index) Browse(ctx context.Context, f ItemFilter) ([]IndexedItem, error) {
	where, args, ok := itemWhere(f)
	if !ok {
		return nil, nil
	}
	args = append(args, max(f.Limit, 1), max(f.Offset, 0))
	return x.query(ctx, `SELECT `+itemCols+` FROM items WHERE `+where+` ORDER BY id DESC LIMIT ? OFFSET ?`, args...)
}

// libraryMatch is the condition "identified as a title of the library": the kind and a
// provider id of the identification are among the library keys (one JSON array argument).
const libraryMatch = `items.subject IN (SELECT x.subject FROM ident_ids x JOIN idents li ON li.subject = x.subject
	WHERE li.status = 'matched' AND li.kind || '|' || x.provider || ':' || x.pid IN (SELECT value FROM json_each(?)))`

// itemWhere is the condition of a filter over items (columns prefixed with "items."). ok is
// false when nothing can match (a text with no words).
func itemWhere(f ItemFilter) (string, []any, bool) {
	q := `1=1`
	var args []any
	if f.SourceID > 0 {
		q += ` AND items.source_id = ?`
		args = append(args, f.SourceID)
	}
	if f.Kind != "" {
		q += ` AND items.kind = ?`
		args = append(args, f.Kind)
	}
	for _, col := range facetCols {
		v := map[string]string{"quality": f.Quality, "codec": f.Codec, "audio": f.Audio, "lang": f.Lang, "subs": f.Subs}[col]
		switch v {
		case "":
		case "-": // "none": the column is empty
			q += ` AND coalesce(items.` + col + `, '') = ''`
		default:
			q += ` AND items.` + col + ` = ?`
			args = append(args, v)
		}
	}
	switch f.Identified {
	case "yes":
		q += ` AND items.subject IN (SELECT subject FROM idents WHERE status = 'matched')`
	case "no":
		q += ` AND items.subject NOT IN (SELECT subject FROM idents WHERE status = 'matched')`
	}
	switch f.InLibrary {
	case "yes":
		q += ` AND ` + libraryMatch
		args = append(args, jsonList(f.Library))
	case "no":
		q += ` AND NOT ` + libraryMatch
		args = append(args, jsonList(f.Library))
	}
	if f.Text != "" {
		fts := textnorm.FTSQuery(textnorm.Title(f.Text))
		if fts == "" {
			return "", nil, false
		}
		q += ` AND items.id IN (SELECT rowid FROM items_fts WHERE items_fts MATCH ?)`
		args = append(args, fts)
	}
	return q, args, true
}

// jsonList encodes a list of strings for json_each (never "null").
func jsonList(list []string) string {
	if len(list) == 0 {
		return "[]"
	}
	b, _ := json.Marshal(list)
	return string(b)
}

// LibraryKey is how a library title is matched to identified releases: "<kind>|<provider>:<id>".
func LibraryKey(kind core.MediaKind, provider, id string) string {
	return string(kind) + "|" + provider + ":" + id
}

// groupKey groups the releases of a series: by what it was identified as, else by its title;
// any other release is a group of its own.
const groupKey = `CASE
	WHEN g.subject IS NOT NULL THEN CASE WHEN g.kind = 'tv' AND g.pkey <> '' THEN 'k:' || g.pkey ELSE 'i:' || items.id END
	WHEN items.kind = 'tv' AND items.subject NOT IN ('', '-') THEN 's:' || items.subject
	ELSE 'i:' || items.id END`

const groupFrom = ` FROM items LEFT JOIN idents g ON g.subject = items.subject AND g.status = 'matched' WHERE `

// ItemGroup is one line of the Available page: a series with all its releases, or a release.
type ItemGroup struct {
	Key      string
	Count    int         // releases
	Episodes int         // distinct season and episode numbers among them
	Latest   IndexedItem // the newest release
}

// BrowseGroups lists the groups of the items matching f, the newest first; Limit and Offset
// count groups.
func (x Index) BrowseGroups(ctx context.Context, f ItemFilter) ([]ItemGroup, error) {
	where, args, ok := itemWhere(f)
	if !ok {
		return nil, nil
	}
	args = append(args, max(f.Limit, 1), max(f.Offset, 0))
	rows, err := x.R.QueryContext(ctx, `SELECT `+groupKey+` AS gkey, max(items.id) AS last, count(*),
		count(DISTINCT coalesce(items.season, 0) * 100000 + coalesce(items.episode, 0))`+groupFrom+where+`
		GROUP BY gkey ORDER BY last DESC LIMIT ? OFFSET ?`, args...)
	if err != nil {
		return nil, err
	}
	var out []ItemGroup
	var ids []any
	for rows.Next() {
		var g ItemGroup
		if err := rows.Scan(&g.Key, &g.Latest.ID, &g.Count, &g.Episodes); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, g)
		ids = append(ids, g.Latest.ID)
	}
	rows.Close()
	if err := rows.Err(); err != nil || len(out) == 0 {
		return out, err
	}
	items, err := x.query(ctx, `SELECT `+itemCols+` FROM items WHERE id IN (`+strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")+`)`, ids...)
	if err != nil {
		return nil, err
	}
	byID := map[int64]IndexedItem{}
	for _, it := range items {
		byID[it.ID] = it
	}
	for i := range out {
		out[i].Latest = byID[out[i].Latest.ID]
	}
	return out, nil
}

// GroupItems lists the releases of one group matching f, by season and episode, newest first.
func (x Index) GroupItems(ctx context.Context, f ItemFilter, key string, limit int) ([]IndexedItem, error) {
	where, args, ok := itemWhere(f)
	if !ok {
		return nil, nil
	}
	args = append(args, key, max(limit, 1))
	return x.query(ctx, `SELECT `+itemCols+` FROM items WHERE id IN (SELECT items.id`+groupFrom+where+` AND `+groupKey+` = ?)
		ORDER BY coalesce(season, 0) DESC, coalesce(episode, 0) DESC, id DESC LIMIT ?`, args...)
}
