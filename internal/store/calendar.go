package store

import (
	"context"
	"database/sql"
)

// CalendarRelease is a release of the calendar asked to the providers (in the library or not).
type CalendarRelease struct {
	Kind         string // movie | tv
	TMDBID       string
	Title        string
	Year         int
	Day          string // YYYY-MM-DD
	What         string // theatrical | digital | physical | airs
	Country      string // movies only
	Season       int
	Episode      int
	EpisodeTitle string
	Poster       string
	Popularity   float64
}

// ReplaceCalendarReleases replaces the releases of these kinds between from and to (days,
// inclusive) with rs.
func (a App) ReplaceCalendarReleases(ctx context.Context, kinds []string, from, to string, rs []CalendarRelease) error {
	return a.Tx(ctx, func(tx *sql.Tx) error {
		for _, k := range kinds {
			if _, err := tx.ExecContext(ctx, `DELETE FROM calendar_releases WHERE kind = ? AND day BETWEEN ? AND ?`, k, from, to); err != nil {
				return err
			}
		}
		for _, r := range rs {
			if _, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO calendar_releases
				(kind, tmdb_id, title, year, day, what, country, season, episode, episode_title, poster, popularity)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				r.Kind, r.TMDBID, r.Title, r.Year, r.Day, r.What, r.Country, r.Season, r.Episode, r.EpisodeTitle, r.Poster, r.Popularity); err != nil {
				return err
			}
		}
		return nil
	})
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
