package tmdb

import (
	"context"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"time"
)

// Discovered is a movie or series TMDB lists for a period, with its popularity.
type Discovered struct {
	ID         string
	Title      string // in the library language when TMDB has it
	Year       int
	Poster     string
	Popularity float64
}

type discoverPage struct {
	Page       int `json:"page"`
	TotalPages int `json:"total_pages"`
	Results    []struct {
		searchResult
		Popularity float64 `json:"popularity"`
	} `json:"results"`
}

// discover pages through a discover query, most popular first, until the results are less
// popular than minPopularity or maxPages pages were read.
func (c *Client) discover(ctx context.Context, path string, v url.Values, tv bool, minPopularity float64, maxPages int) ([]Discovered, error) {
	if lang := c.language(); lang != "" {
		v.Set("language", lang)
	}
	v.Set("sort_by", "popularity.desc")
	v.Set("include_adult", "false")
	var out []Discovered
	for page := 1; page <= maxPages; page++ {
		v.Set("page", strconv.Itoa(page))
		var p discoverPage
		if err := c.get(ctx, path, v, 24*time.Hour, &p); err != nil {
			return out, err
		}
		for _, r := range p.Results {
			if r.Popularity < minPopularity {
				return out, nil
			}
			d := Discovered{ID: strconv.FormatInt(r.ID, 10), Title: r.Title, Year: year(r.ReleaseDate), Popularity: r.Popularity}
			if tv {
				d.Title, d.Year = r.Name, year(r.FirstAirDate)
			}
			if r.PosterPath != "" {
				d.Poster = ImageBase + "w342" + r.PosterPath
			}
			out = append(out, d)
		}
		if page >= p.TotalPages {
			break
		}
	}
	return out, nil
}

// DiscoverMovies lists the movies released in a country between from and to (YYYY-MM-DD) in
// cinemas, digital or on disc.
func (c *Client) DiscoverMovies(ctx context.Context, country, from, to string, minPopularity float64, maxPages int) ([]Discovered, error) {
	v := url.Values{"region": {country}, "with_release_type": {"2|3|4|5"},
		"release_date.gte": {from}, "release_date.lte": {to}}
	return c.discover(ctx, "/discover/movie", v, false, minPopularity, maxPages)
}

// DiscoverTV lists the series of a country (its origin) with an episode airing between from
// and to (YYYY-MM-DD).
func (c *Client) DiscoverTV(ctx context.Context, country, from, to string, minPopularity float64, maxPages int) ([]Discovered, error) {
	v := url.Values{"with_origin_country": {country}, "air_date.gte": {from}, "air_date.lte": {to}}
	return c.discover(ctx, "/discover/tv", v, true, minPopularity, maxPages)
}

// AiringEpisode is an episode of a series airing in a period.
type AiringEpisode struct {
	Season, Episode int
	Title           string
	AirDate         string
}

// EpisodesAiring returns the episodes of a series airing between from and to: those of its
// latest season that started by then, and of the season before when that one started in the
// period.
func (c *Client) EpisodesAiring(ctx context.Context, id, from, to string) ([]AiringEpisode, error) {
	var d struct {
		Seasons []struct {
			SeasonNumber int    `json:"season_number"`
			AirDate      string `json:"air_date"`
		} `json:"seasons"`
	}
	if err := c.get(ctx, "/tv/"+url.PathEscape(id), nil, 24*time.Hour, &d); err != nil {
		return nil, err
	}
	var seasons []int
	sort.Slice(d.Seasons, func(i, j int) bool { return d.Seasons[i].SeasonNumber > d.Seasons[j].SeasonNumber })
	for _, s := range d.Seasons {
		if s.SeasonNumber == 0 || s.AirDate == "" || s.AirDate > to {
			continue
		}
		seasons = append(seasons, s.SeasonNumber)
		if s.AirDate < from || len(seasons) == 2 {
			break
		}
	}
	var out []AiringEpisode
	var failed error // a season that cannot be read does not hide the others
	for _, n := range seasons {
		var sd seasonDetails
		if err := c.get(ctx, fmt.Sprintf("/tv/%s/season/%d", url.PathEscape(id), n), nil, 24*time.Hour, &sd); err != nil {
			failed = err
			continue
		}
		for _, ep := range sd.Episodes {
			if ep.AirDate >= from && ep.AirDate <= to {
				out = append(out, AiringEpisode{Season: ep.SeasonNumber, Episode: ep.EpisodeNumber, Title: ep.Name, AirDate: ep.AirDate})
			}
		}
	}
	if len(out) == 0 && failed != nil {
		return nil, failed
	}
	return out, nil
}
