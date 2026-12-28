package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/kit/textnorm"
)

const entityCols = `id, kind, coalesce(parent_id, 0), title, coalesce(year, 0), coalesce(season, 0), coalesce(episode, 0),
	ids_json, images_json, extra_json, overview, monitored, coalesce(profile_id, 0), coalesce(root_id, 0), path, added_at`

func scanEntity(sc interface{ Scan(...any) error }) (core.Entity, error) {
	var e core.Entity
	var ids, imgs, extra string
	var added int64
	err := sc.Scan(&e.ID, &e.Kind, &e.ParentID, &e.Title, &e.Year, &e.Season, &e.Episode,
		&ids, &imgs, &extra, &e.Overview, &e.Monitored, &e.ProfileID, &e.RootID, &e.Path, &added)
	if err != nil {
		return e, err
	}
	e.AddedAt = time.Unix(added, 0)
	_ = json.Unmarshal([]byte(ids), &e.IDs)
	_ = json.Unmarshal([]byte(imgs), &e.ImageRefs)
	_ = json.Unmarshal([]byte(extra), &e.Extra)
	if e.IDs == nil {
		e.IDs = map[string]string{}
	}
	if e.Extra == nil {
		e.Extra = map[string]string{}
	}
	return e, nil
}

func jsonOf(m map[string]string) string {
	if len(m) == 0 {
		return "{}"
	}
	b, _ := json.Marshal(m)
	return string(b)
}

func nullID(id int64) any {
	if id <= 0 {
		return nil
	}
	return id
}

// SaveEntity inserts (ID 0) or updates an entity.
func (a App) SaveEntity(ctx context.Context, e core.Entity) (int64, error) {
	return saveEntity(ctx, a.W, e)
}

type execer interface {
	ExecContext(ctx context.Context, q string, args ...any) (sql.Result, error)
}

func saveEntity(ctx context.Context, db execer, e core.Entity) (int64, error) {
	if !e.Kind.Valid() {
		return 0, fmt.Errorf("unknown kind %q", e.Kind)
	}
	norm := textnorm.Title(e.Title)
	if e.ID == 0 {
		res, err := db.ExecContext(ctx, `INSERT INTO entities(kind, parent_id, title, title_norm, year, season, episode,
			ids_json, images_json, extra_json, overview, monitored, profile_id, root_id, path)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			e.Kind, nullID(e.ParentID), e.Title, norm, e.Year, e.Season, e.Episode,
			jsonOf(e.IDs), jsonOf(e.ImageRefs), jsonOf(e.Extra), e.Overview, e.Monitored, nullID(e.ProfileID), nullID(e.RootID), e.Path)
		if err != nil {
			return 0, fmt.Errorf("create entity %s: %w", e.Title, err)
		}
		return res.LastInsertId()
	}
	_, err := db.ExecContext(ctx, `UPDATE entities SET kind = ?, parent_id = ?, title = ?, title_norm = ?, year = ?, season = ?, episode = ?,
		ids_json = ?, images_json = ?, extra_json = ?, overview = ?, monitored = ?, profile_id = ?, root_id = ?, path = ? WHERE id = ?`,
		e.Kind, nullID(e.ParentID), e.Title, norm, e.Year, e.Season, e.Episode,
		jsonOf(e.IDs), jsonOf(e.ImageRefs), jsonOf(e.Extra), e.Overview, e.Monitored, nullID(e.ProfileID), nullID(e.RootID), e.Path, e.ID)
	if err != nil {
		return 0, fmt.Errorf("update entity %d: %w", e.ID, err)
	}
	return e.ID, nil
}

// Entity returns one entity.
func (a App) Entity(ctx context.Context, id int64) (core.Entity, error) {
	e, err := scanEntity(a.R.QueryRowContext(ctx, `SELECT `+entityCols+` FROM entities WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return e, core.ErrNotFound
	}
	return e, err
}

// EntityFilter selects entities.
type EntityFilter struct {
	Kind      core.MediaKind
	ParentID  int64 // -1 = only top level (no parent)
	Season    int   // with ParentID: only this season (0 = all)
	Monitored *bool
	Search    string // substring of the title
	TitleNorm []string
	Limit     int
	Offset    int
}

// Entities lists entities matching f, by title.
func (a App) Entities(ctx context.Context, f EntityFilter) ([]core.Entity, error) {
	var where []string
	var args []any
	if f.Kind != "" {
		where = append(where, "kind = ?")
		args = append(args, f.Kind)
	}
	switch {
	case f.ParentID < 0:
		where = append(where, "parent_id IS NULL")
	case f.ParentID > 0:
		where = append(where, "parent_id = ?")
		args = append(args, f.ParentID)
		if f.Season > 0 {
			where = append(where, "season = ?")
			args = append(args, f.Season)
		}
	}
	if f.Monitored != nil {
		where = append(where, "monitored = ?")
		args = append(args, *f.Monitored)
	}
	if f.Search != "" {
		where = append(where, `title LIKE ? ESCAPE '\'`)
		args = append(args, "%"+likeEscaper.Replace(f.Search)+"%")
	}
	if len(f.TitleNorm) > 0 {
		where = append(where, "title_norm IN ("+strings.TrimSuffix(strings.Repeat("?,", len(f.TitleNorm)), ",")+")")
		for _, t := range f.TitleNorm {
			args = append(args, t)
		}
	}
	q := `SELECT ` + entityCols + ` FROM entities`
	if len(where) > 0 {
		q += " WHERE " + strings.Join(where, " AND ")
	}
	q += " ORDER BY title_norm, year, season, episode"
	if f.Limit > 0 {
		q += fmt.Sprintf(" LIMIT %d OFFSET %d", f.Limit, f.Offset)
	}
	rows, err := a.R.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []core.Entity
	for rows.Next() {
		e, err := scanEntity(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// EpisodesAiring lists the episodes of the series in the library whose air date (YYYY-MM-DD)
// falls between from and to, both included: one query for the calendar instead of one per series.
// (The air date index drives it: "+parent_id" keeps the planner off the parent index, which
// would read every episode of every series.)
func (a App) EpisodesAiring(ctx context.Context, from, to string) ([]core.Entity, error) {
	rows, err := a.R.QueryContext(ctx, `SELECT `+entityCols+` FROM entities
		WHERE json_extract(extra_json, '$.air_date') BETWEEN ? AND ?
		AND +parent_id IN (SELECT id FROM entities WHERE kind = ? AND parent_id IS NULL)
		ORDER BY parent_id, season, episode`, from, to, core.KindTV)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []core.Entity
	for rows.Next() {
		e, err := scanEntity(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// CalendarMovies are the top-level movies with only what the calendar shows of them: id,
// title, year, TMDB id, poster and the extras holding their names (forced, translated) and
// release dates. Much
// lighter than Entities on a big library.
func (a App) CalendarMovies(ctx context.Context) ([]core.Entity, error) {
	rows, err := a.R.QueryContext(ctx, `SELECT id, title, coalesce(year, 0),
		coalesce(json_extract(ids_json, '$.tmdb'), ''), coalesce(json_extract(images_json, '$.poster'), ''),
		coalesce(json_extract(extra_json, '$.name_title'), ''), coalesce(json_extract(extra_json, '$.local_title'), ''),
		coalesce(json_extract(extra_json, '$.local_language'), ''), coalesce(json_extract(extra_json, '$.release_date'), ''),
		coalesce(json_extract(extra_json, '$.digital_release'), ''), coalesce(json_extract(extra_json, '$.`+core.ExtraReleaseDates+`'), '')
		FROM entities WHERE kind = ? AND parent_id IS NULL`, core.KindMovie)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []core.Entity
	for rows.Next() {
		e := core.Entity{Kind: core.KindMovie, IDs: map[string]string{}, ImageRefs: map[string]string{}, Extra: map[string]string{}}
		var tmdb, poster, name, local, localLang, rel, dig, dates string
		if err := rows.Scan(&e.ID, &e.Title, &e.Year, &tmdb, &poster, &name, &local, &localLang, &rel, &dig, &dates); err != nil {
			return nil, err
		}
		set := func(m map[string]string, k, v string) {
			if v != "" {
				m[k] = v
			}
		}
		set(e.IDs, "tmdb", tmdb)
		set(e.ImageRefs, "poster", poster)
		set(e.Extra, "name_title", name)
		set(e.Extra, "local_title", local)
		set(e.Extra, "local_language", localLang)
		set(e.Extra, "release_date", rel)
		set(e.Extra, "digital_release", dig)
		set(e.Extra, core.ExtraReleaseDates, dates)
		out = append(out, e)
	}
	return out, rows.Err()
}

// EntityByProviderID finds a top-level entity of a kind by provider id (e.g. tmdb, 438631).
func (a App) EntityByProviderID(ctx context.Context, kind core.MediaKind, provider, id string) (core.Entity, error) {
	e, err := scanEntity(a.R.QueryRowContext(ctx, `SELECT `+entityCols+` FROM entities
		WHERE kind = ? AND parent_id IS NULL AND json_extract(ids_json, '$.'||?) = ?`, kind, provider, id))
	if errors.Is(err, sql.ErrNoRows) {
		return e, core.ErrNotFound
	}
	return e, err
}

// CountEntities counts top-level entities of a kind.
func (a App) CountEntities(ctx context.Context, kind core.MediaKind) int {
	var n int
	a.R.QueryRowContext(ctx, `SELECT count(*) FROM entities WHERE kind = ? AND parent_id IS NULL`, kind).Scan(&n)
	return n
}

// DeleteEntity removes an entity, its children and everything that refers to them.
func (a App) DeleteEntity(ctx context.Context, id int64) error {
	return a.Tx(ctx, func(tx *sql.Tx) error {
		ids := []any{id}
		rows, err := tx.QueryContext(ctx, `SELECT id FROM entities WHERE parent_id = ?`, id)
		if err != nil {
			return err
		}
		for rows.Next() {
			var c int64
			rows.Scan(&c)
			ids = append(ids, c)
		}
		rows.Close()
		in := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
		for _, q := range []string{
			`DELETE FROM entity_tags WHERE entity_id IN (` + in + `)`,
			`DELETE FROM file_links WHERE entity_id IN (` + in + `)`,
			`UPDATE library_files SET entity_id = NULL, status = 'unmapped' WHERE entity_id IN (` + in + `)`,
			`DELETE FROM jobs WHERE entity_id IN (` + in + `)`,
			`UPDATE history SET entity_id = NULL WHERE entity_id IN (` + in + `)`,
			`UPDATE media_requests SET entity_id = NULL WHERE entity_id IN (` + in + `)`,
			`DELETE FROM entities WHERE parent_id = ?`,
			`DELETE FROM entities WHERE id = ?`,
		} {
			args := ids
			if strings.Contains(q, "parent_id = ?") || strings.HasSuffix(q, "WHERE id = ?") {
				args = []any{id}
			}
			if _, err := tx.ExecContext(ctx, q, args...); err != nil {
				return fmt.Errorf("delete entity %d: %w", id, err)
			}
		}
		return nil
	})
}

// SetMonitored changes the monitored flag of an entity.
func (a App) SetMonitored(ctx context.Context, id int64, monitored bool) error {
	_, err := a.W.ExecContext(ctx, `UPDATE entities SET monitored = ? WHERE id = ?`, monitored, id)
	return err
}

// likeEscaper makes % and _ in a search match themselves.
var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
