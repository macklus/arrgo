package store

import (
	"context"
	"database/sql"
	"strings"
)

// CalendarRelease is a release of the calendar asked to the providers (in the library or not).
// Country is where a movie is released, or the country a series comes from.
type CalendarRelease struct {
	Kind         string // movie | tv
	TMDBID       string
	Title        string
	Year         int
	Day          string // YYYY-MM-DD
	What         string // theatrical | digital | physical | airs
	Country      string
	Season       int
	Episode      int
	EpisodeTitle string
	Poster       string
	Popularity   float64
}

// SaveCalendarReleases stores releases as they are asked, replacing the same ones.
func (a App) SaveCalendarReleases(ctx context.Context, rs []CalendarRelease) error {
	if len(rs) == 0 {
		return nil
	}
	return a.Tx(ctx, func(tx *sql.Tx) error {
		for _, r := range rs {
			if _, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO calendar_releases
				(kind, tmdb_id, title, year, day, what, country, season, episode, episode_title, poster, popularity, fetched_at)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, unixepoch())`,
				r.Kind, r.TMDBID, r.Title, r.Year, r.Day, r.What, r.Country, r.Season, r.Episode, r.EpisodeTitle, r.Poster, r.Popularity); err != nil {
				return err
			}
		}
		return nil
	})
}

// DeleteStaleCalendarReleases removes the releases of these kinds between from and to (days,
// inclusive) not asked again since the unix time since: a refresh of the period that ended
// keeps only what the providers still list.
func (a App) DeleteStaleCalendarReleases(ctx context.Context, kinds []string, from, to string, since int64) error {
	for _, k := range kinds {
		if _, err := a.W.ExecContext(ctx, `DELETE FROM calendar_releases WHERE kind = ? AND day BETWEEN ? AND ? AND fetched_at < ?`,
			k, from, to, since); err != nil {
			return err
		}
	}
	return nil
}

// KeepCalendarCountries removes the releases of countries no longer chosen.
func (a App) KeepCalendarCountries(ctx context.Context, countries []string) error {
	if len(countries) == 0 {
		return nil
	}
	q := `DELETE FROM calendar_releases WHERE country NOT IN (?` + strings.Repeat(", ?", len(countries)-1) + `)`
	args := make([]any, len(countries))
	for i, c := range countries {
		args[i] = c
	}
	_, err := a.W.ExecContext(ctx, q, args...)
	return err
}

// CalendarReleases lists the releases between from and to (days, inclusive) at least as
// popular as minPopularity, by day.
func (a App) CalendarReleases(ctx context.Context, from, to string, minPopularity float64) ([]CalendarRelease, error) {
	rows, err := a.R.QueryContext(ctx, `SELECT kind, tmdb_id, title, year, day, what, country, season, episode, episode_title, poster, popularity
		FROM calendar_releases WHERE day BETWEEN ? AND ? AND popularity >= ? ORDER BY day, popularity DESC`, from, to, minPopularity)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []CalendarRelease
	for rows.Next() {
		var r CalendarRelease
		if err := rows.Scan(&r.Kind, &r.TMDBID, &r.Title, &r.Year, &r.Day, &r.What, &r.Country, &r.Season, &r.Episode,
			&r.EpisodeTitle, &r.Poster, &r.Popularity); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// PurgeCalendarReleases removes the releases before day.
func (a App) PurgeCalendarReleases(ctx context.Context, before string) (int64, error) {
	res, err := a.W.ExecContext(ctx, `DELETE FROM calendar_releases WHERE day < ?`, before)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
