package app

import (
	"context"
	"slices"
	"time"

	"github.com/macklus/arrgo/internal/catalog/providers/tmdb"
	"github.com/macklus/arrgo/internal/store"
	"github.com/macklus/arrgo/internal/web"
)

// releasePages caps how many TMDB result pages (20 titles each) a period asks per country.
const releasePages = 5

// fetchReleases asks TMDB for the releases between from and to (YYYY-MM-DD) that are popular
// enough, in the library or not, only for the chosen countries: movies reaching cinemas, digital
// or disc there, and episodes of the series from there. Each title is stored as soon as it is
// asked, so the calendar fills while it runs; once it ends, the period's releases not listed any
// more are removed. step counts each title asked (the calendar refresh shows it); grow adds to
// the titles to ask.
func (a *App) fetchReleases(ctx context.Context, lo, hi string, grow func(int), step func()) (int, error) {
	if a.TMDB == nil || !a.TMDB.Configured() {
		return 0, nil
	}
	kinds := web.CalendarReleaseKinds(ctx, a.Repo)
	if len(kinds) == 0 {
		return 0, nil
	}
	countries := web.ReleaseCountries(ctx, a.Repo)
	if err := a.Repo.KeepCalendarCountries(ctx, countries); err != nil {
		return 0, err
	}
	since := time.Now().Unix()
	minPop := web.CalendarMinPopularity(ctx, a.Repo)
	saved := 0
	save := func(rows []store.CalendarRelease) error {
		saved += len(rows)
		return a.Repo.SaveCalendarReleases(ctx, rows)
	}
	type title struct {
		tmdb.Discovered
		country string // where it was found (series: its origin)
	}
	if slices.Contains(kinds, "movie") {
		seen := map[string]bool{}
		var movies []title
		for _, cc := range countries {
			found, err := a.TMDB.DiscoverMovies(ctx, cc, lo, hi, minPop, releasePages)
			if err != nil {
				return saved, err
			}
			for _, d := range found {
				if !seen[d.ID] {
					seen[d.ID] = true
					movies = append(movies, title{d, cc})
				}
			}
		}
		grow(len(movies))
		for _, m := range movies {
			if ctx.Err() != nil {
				return saved, ctx.Err()
			}
			rd, err := a.TMDB.ReleaseDates(ctx, m.ID)
			step()
			if err != nil {
				a.Log.Debug("calendar releases: release dates", "tmdb", m.ID, "err", err)
				continue
			}
			var rows []store.CalendarRelease
			for _, cc := range countries {
				r := rd[cc]
				for _, kd := range [][2]string{{"theatrical", r.Theatrical}, {"digital", r.Digital}, {"physical", r.Physical}} {
					if kd[1] >= lo && kd[1] <= hi {
						rows = append(rows, store.CalendarRelease{Kind: "movie", TMDBID: m.ID, Title: m.Title, Year: m.Year, Day: kd[1],
							What: kd[0], Country: cc, Poster: m.Poster, Popularity: m.Popularity})
					}
				}
			}
			if err := save(rows); err != nil {
				return saved, err
			}
			time.Sleep(releaseDatesPause)
		}
	}
	if slices.Contains(kinds, "tv") {
		seen := map[string]bool{}
		var shows []title
		for _, cc := range countries {
			found, err := a.TMDB.DiscoverTV(ctx, cc, lo, hi, minPop, releasePages)
			if err != nil {
				return saved, err
			}
			for _, d := range found {
				if !seen[d.ID] {
					seen[d.ID] = true
					shows = append(shows, title{d, cc})
				}
			}
		}
		grow(len(shows))
		for _, sh := range shows {
			if ctx.Err() != nil {
				return saved, ctx.Err()
			}
			eps, err := a.TMDB.EpisodesAiring(ctx, sh.ID, lo, hi)
			step()
			if err != nil {
				a.Log.Debug("calendar releases: episodes", "tmdb", sh.ID, "err", err)
				continue
			}
			var rows []store.CalendarRelease
			for _, ep := range eps {
				rows = append(rows, store.CalendarRelease{Kind: "tv", TMDBID: sh.ID, Title: sh.Title, Year: sh.Year, Day: ep.AirDate,
					What: "airs", Country: sh.country, Season: ep.Season, Episode: ep.Episode, EpisodeTitle: ep.Title,
					Poster: sh.Poster, Popularity: sh.Popularity})
			}
			if err := save(rows); err != nil {
				return saved, err
			}
			time.Sleep(releaseDatesPause)
		}
	}
	return saved, a.Repo.DeleteStaleCalendarReleases(ctx, kinds, lo, hi, since)
}

// dailyReleases keeps the releases of this month's calendar (with the days around it) and
// next month's, from TMDB's cache when it has them, and forgets those older than a year.
func (a *App) dailyReleases(ctx context.Context) {
	now := time.Now().UTC()
	month := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	lo, hi := month.AddDate(0, 0, -7).Format("2006-01-02"), month.AddDate(0, 2, 7).Format("2006-01-02")
	if n, err := a.fetchReleases(ctx, lo, hi, func(int) {}, func() {}); err != nil {
		a.Log.Warn("calendar releases", "err", err)
	} else if n > 0 {
		a.Log.Info("calendar releases updated", "releases", n)
	}
	_, _ = a.Repo.PurgeCalendarReleases(ctx, now.AddDate(-1, 0, 0).Format("2006-01-02"))
}
