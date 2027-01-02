// Package anilist resolves anime series and films with the AniList GraphQL API.
package anilist

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/macklus/arrgo/internal/catalog"
	"github.com/macklus/arrgo/internal/core"
)

// Interval between the first calls: AniList allows 90 a minute, but only 30 while it runs
// degraded (as it has for long stretches), so arrgo starts under 30. Each answer says the
// current limit (X-RateLimit-Limit) and the spacing follows it, 10% below.
const Interval = 2100 * time.Millisecond

// DefaultURL is the AniList GraphQL endpoint.
const DefaultURL = "https://graphql.anilist.co"

// Info describes the provider for Settings → Metadata providers.
var Info = catalog.Info{
	Name:  "anilist",
	Label: "AniList",
	Kinds: []core.MediaKind{core.KindTV, core.KindMovie},
	Role:  catalog.RoleSearch,
	About: "Finds anime series and films by romaji, English or native title, with their MyAnimeList id, cover art and episode count.",
	Terms: "Free, no key. arrgo asks at most 28 times a minute (AniList allows 90, or 30 while degraded) and waits when told to. Non-commercial use; commercial use needs AniList's permission.",
}

// Client is the AniList provider (anime).
type Client struct {
	URL string
	G   *catalog.JSONGetter
}

// New returns a client that stays under AniList's 90 requests per minute. AniList needs no
// credentials for public data, so cred is unused.
func New(base string, cache catalog.Cache, _ catalog.Creds) *Client {
	if base == "" {
		base = DefaultURL
	}
	g := &catalog.JSONGetter{Name: Info.Name, Cache: cache, Interval: Interval, PerMinute: "X-RateLimit-Limit"}
	// GraphQL may report errors with HTTP 200: return them and keep them out of the cache.
	g.Check = func(b []byte) error {
		var res struct {
			Errors []gqlError `json:"errors"`
		}
		if json.Unmarshal(b, &res) == nil && len(res.Errors) > 0 {
			return errors.New("anilist: " + res.Errors[0].Message)
		}
		return nil
	}
	return &Client{URL: base, G: g}
}

var (
	_ core.MetadataProvider = (*Client)(nil)
	_ core.IDKeyer          = (*Client)(nil)
)

func (c *Client) Name() string            { return Info.Name }
func (c *Client) Kinds() []core.MediaKind { return Info.Kinds }
func (c *Client) IDKey() string           { return Info.Name }

const mediaFields = `id idMal format status episodes duration genres synonyms
title { romaji english native }
description(asHtml: false)
startDate { year month day }
coverImage { extraLarge large }
bannerImage`

const searchQuery = `query ($search: String, $year: Int) {
  Page(perPage: 20) {
    media(search: $search, type: ANIME, seasonYear: $year, isAdult: false, sort: SEARCH_MATCH) { ` + mediaFields + ` }
  }
}`

// pageQuery reads the catalogue by id after the last one read (keyset): AniList refuses
// pages past the first 5,000 results (page 101 of 50 is an HTTP 400), so it is always page 1.
const pageQuery = `query ($after: Int) {
  Page(page: 1, perPage: 50) {
    pageInfo { hasNextPage }
    media(type: ANIME, isAdult: false, sort: ID, id_greater: $after) { popularity ` + mediaFields + ` }
  }
}`

const getQuery = `query ($id: Int) { Media(id: $id, type: ANIME) { ` + mediaFields + ` } }`

type media struct {
	ID       int64    `json:"id"`
	IDMal    *int64   `json:"idMal"`
	Format   string   `json:"format"`
	Status   string   `json:"status"`
	Episodes *int     `json:"episodes"`
	Duration *int     `json:"duration"`
	Genres   []string `json:"genres"`
	Synonyms []string `json:"synonyms"`
	Title    struct {
		Romaji  string `json:"romaji"`
		English string `json:"english"`
		Native  string `json:"native"`
	} `json:"title"`
	Description string `json:"description"`
	StartDate   struct {
		Year, Month, Day *int
	} `json:"startDate"`
	CoverImage struct {
		ExtraLarge string `json:"extraLarge"`
		Large      string `json:"large"`
	} `json:"coverImage"`
	BannerImage string  `json:"bannerImage"`
	Popularity  float64 `json:"popularity"` // users with it in their lists (page query only)
}

type gqlError struct {
	Message string `json:"message"`
}

var tagRE = regexp.MustCompile(`<[^>]*>`)

func kindOf(format string) core.MediaKind {
	if format == "MOVIE" {
		return core.KindMovie
	}
	return core.KindTV
}

var statuses = map[string]string{"FINISHED": "Ended", "RELEASING": "Continuing", "NOT_YET_RELEASED": "Upcoming",
	"CANCELLED": "Cancelled", "HIATUS": "Hiatus"}

func (m media) entity() core.Entity {
	e := core.Entity{Kind: kindOf(m.Format), IDs: map[string]string{Info.Name: strconv.FormatInt(m.ID, 10)}, Extra: map[string]string{}}
	// Releases of anime are mostly named in romaji; English is the fallback.
	e.Title = m.Title.Romaji
	if e.Title == "" {
		e.Title = m.Title.English
	}
	if m.Title.Native != "" {
		e.Extra["original_title"] = m.Title.Native
	}
	seen := map[string]bool{e.Title: true}
	var alts []string
	for _, t := range append([]string{m.Title.English, m.Title.Romaji, m.Title.Native}, m.Synonyms...) {
		if t != "" && !seen[t] {
			seen[t] = true
			alts = append(alts, t)
		}
	}
	if len(alts) > 0 {
		e.Extra["alt_titles"] = strings.Join(alts, "|")
	}
	if m.IDMal != nil && *m.IDMal > 0 {
		e.IDs["mal"] = strconv.FormatInt(*m.IDMal, 10)
	}
	e.Overview = strings.TrimSpace(html.UnescapeString(tagRE.ReplaceAllString(strings.ReplaceAll(m.Description, "<br>", "\n"), "")))
	if d := m.StartDate; d.Year != nil {
		e.Year = *d.Year
		if d.Month != nil && d.Day != nil {
			key := "air_date"
			if e.Kind == core.KindMovie {
				key = "release_date"
			}
			e.Extra[key] = fmt.Sprintf("%04d-%02d-%02d", *d.Year, *d.Month, *d.Day)
		}
	}
	if s := statuses[m.Status]; s != "" {
		e.Extra["status"] = s
	}
	if m.Duration != nil && *m.Duration > 0 {
		e.Extra["runtime"] = strconv.Itoa(*m.Duration)
	}
	if len(m.Genres) > 0 {
		e.Extra["genres"] = strings.Join(m.Genres, ", ")
	}
	e.ImageRefs = map[string]string{}
	if p := m.CoverImage.ExtraLarge; p != "" {
		e.ImageRefs["poster"] = p
	} else if m.CoverImage.Large != "" {
		e.ImageRefs["poster"] = m.CoverImage.Large
	}
	if m.BannerImage != "" {
		e.ImageRefs["fanart"] = m.BannerImage
	}
	return e
}

func (c *Client) post(ctx context.Context, query string, vars map[string]any, ttl time.Duration, data any) error {
	var res struct {
		Data   any        `json:"data"`
		Errors []gqlError `json:"errors"`
	}
	res.Data = data
	if err := c.G.Post(ctx, c.URL, map[string]any{"query": query, "variables": vars}, ttl, &res); err != nil {
		return err
	}
	if len(res.Errors) > 0 {
		return errors.New("anilist: " + res.Errors[0].Message)
	}
	return nil
}

// Lookup searches anime by title; films are KindMovie, everything else KindTV.
func (c *Client) Lookup(ctx context.Context, q core.Query) ([]core.Entity, error) {
	vars := map[string]any{"search": strings.TrimSpace(q.Text)}
	if q.Year > 0 {
		vars["year"] = q.Year
	}
	var data struct {
		Page struct {
			Media []media `json:"media"`
		} `json:"Page"`
	}
	if err := c.post(ctx, searchQuery, vars, 24*time.Hour, &data); err != nil {
		return nil, err
	}
	var out []core.Entity
	for _, m := range data.Page.Media {
		if q.Kind != "" && kindOf(m.Format) != q.Kind {
			continue
		}
		out = append(out, m.entity())
	}
	return out, nil
}

// Get returns one anime. AniList only knows the episode count, so a series gets numbered
// episodes 1..N in season 1 (titles empty) when the count is known.
func (c *Client) Get(ctx context.Context, _ core.MediaKind, id string) (*core.Entity, error) {
	n, err := strconv.ParseInt(id, 10, 64)
	if err != nil {
		return nil, fmt.Errorf("anilist: bad id %q: %w", id, core.ErrNotFound)
	}
	var data struct {
		Media *media `json:"Media"`
	}
	if err := c.post(ctx, getQuery, map[string]any{"id": n}, 7*24*time.Hour, &data); err != nil {
		return nil, err
	}
	if data.Media == nil {
		return nil, fmt.Errorf("anilist %s: %w", id, core.ErrNotFound)
	}
	e := data.Media.entity()
	if e.Kind == core.KindTV && data.Media.Episodes != nil {
		for i := 1; i <= *data.Media.Episodes; i++ {
			e.Children = append(e.Children, core.Entity{Kind: core.KindTV, Season: 1, Episode: i,
				Extra: map[string]string{"absolute": strconv.Itoa(i)}})
		}
	}
	return &e, nil
}

// IndexEntry is one anime of AniList's full catalogue, with its popularity.
type IndexEntry struct {
	Entity     core.Entity
	Popularity float64
}

// Page returns the next 50 anime by id after the id after (0 = from the start) of AniList's
// whole anime catalogue, for a local copy, whether more follow and the last id read (after
// when the page is empty), to ask the next page with.
func (c *Client) Page(ctx context.Context, after int64) ([]IndexEntry, bool, int64, error) {
	var data struct {
		Page struct {
			PageInfo struct {
				HasNextPage bool `json:"hasNextPage"`
			} `json:"pageInfo"`
			Media []media `json:"media"`
		} `json:"Page"`
	}
	if err := c.post(ctx, pageQuery, map[string]any{"after": after}, time.Hour, &data); err != nil {
		return nil, false, after, err
	}
	out := make([]IndexEntry, 0, len(data.Page.Media))
	last := after
	for _, m := range data.Page.Media {
		out = append(out, IndexEntry{Entity: m.entity(), Popularity: m.Popularity})
		last = max(last, m.ID)
	}
	// A full page that does not move forward would loop: treat it as the end.
	more := data.Page.PageInfo.HasNextPage && last > after
	return out, more, last, nil
}
