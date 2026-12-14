// Package trakt reads public Trakt lists, watchlists and the popular and trending charts as
// movies and series for import lists. It uses only public data: no OAuth.
package trakt

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/metadata"
)

// DefaultURL is the Trakt API.
const DefaultURL = "https://api.trakt.tv"

// Info describes the provider for Settings → Providers.
var Info = metadata.Info{
	Name:      "trakt",
	Label:     "Trakt",
	Kinds:     []core.MediaKind{core.KindMovie, core.KindTV},
	Role:      metadata.RoleLists,
	About:     "Imports movies and series from public Trakt lists and watchlists, and from Trakt's popular and trending charts.",
	SignupURL: "https://trakt.tv/oauth/applications",
	Terms:     "Free for non-commercial use. Create an API app on Trakt and use its Client ID; only public lists and watchlists can be read. Trakt allows about 1,000 requests every 5 minutes.",
	Fields: []metadata.Field{
		{Name: "client_id", Label: "Client ID", Help: "The Client ID of an app created at trakt.tv/oauth/applications", Required: true},
	},
}

const (
	pageSize = 100
	maxPages = 10
)

// Client reads Trakt's public data.
type Client struct {
	BaseURL string
	G       *metadata.JSONGetter
	cred    metadata.Creds
}

// New returns a Trakt client; cred is read on every call.
func New(base string, cache metadata.Cache, cred metadata.Creds) *Client {
	if base == "" {
		base = DefaultURL
	}
	c := &Client{BaseURL: strings.TrimRight(base, "/"), cred: cred}
	c.G = &metadata.JSONGetter{Name: Info.Name, Cache: cache, Interval: 300 * time.Millisecond, Auth: c.auth}
	return c
}

func (c *Client) clientID() string {
	if c.cred == nil {
		return ""
	}
	return c.cred("client_id")
}

func (c *Client) auth(r *http.Request) {
	r.Header.Set("trakt-api-version", "2")
	r.Header.Set("trakt-api-key", c.clientID())
}

type ids struct {
	Trakt int    `json:"trakt"`
	IMDb  string `json:"imdb"`
	TMDB  int    `json:"tmdb"`
	TVDB  int    `json:"tvdb"`
}

type media struct {
	Title string `json:"title"`
	Year  int    `json:"year"`
	IDs   ids    `json:"ids"`
}

func (m media) entity(kind core.MediaKind) core.Entity {
	e := core.Entity{Kind: kind, Title: m.Title, Year: m.Year, IDs: map[string]string{}}
	put := func(k string, v int) {
		if v > 0 {
			e.IDs[k] = strconv.Itoa(v)
		}
	}
	put("trakt", m.IDs.Trakt)
	put("tmdb", m.IDs.TMDB)
	put("tvdb", m.IDs.TVDB)
	if m.IDs.IMDb != "" {
		e.IDs["imdb"] = m.IDs.IMDb
	}
	return e
}

// item is a list, watchlist or trending entry: the movie or show is wrapped.
type item struct {
	Type  string `json:"type"`
	Movie *media `json:"movie"`
	Show  *media `json:"show"`
}

func (it item) entity() (core.Entity, bool) {
	switch {
	case it.Movie != nil && (it.Type == "" || it.Type == "movie"):
		return it.Movie.entity(core.KindMovie), true
	case it.Show != nil && (it.Type == "" || it.Type == "show"):
		return it.Show.entity(core.KindTV), true
	}
	return core.Entity{}, false // seasons, episodes, people
}

// pages fetches path page by page, decoding each page with decode, which returns how many
// entries the page had. It stops on a short page, after want entries (0 = all) or after
// maxPages pages. (The getter does not expose headers, so X-Pagination-Page-Count is not
// read: a page shorter than the requested size marks the end.)
func (c *Client) pages(path string, size int, decode func(u string) (int, error), want func() bool) error {
	if c.clientID() == "" {
		return metadata.ErrNotConfigured
	}
	sep := "?"
	if strings.Contains(path, "?") {
		sep = "&"
	}
	for page := 1; page <= maxPages; page++ {
		u := c.BaseURL + path + sep + "page=" + strconv.Itoa(page) + "&limit=" + strconv.Itoa(size)
		n, err := decode(u)
		if err != nil {
			return err
		}
		if n < size || !want() {
			return nil
		}
	}
	return nil
}

// items reads a paginated endpoint of wrapped entries.
func (c *Client) items(ctx context.Context, path string, size, limit int) ([]core.Entity, error) {
	var out []core.Entity
	err := c.pages(path, size, func(u string) (int, error) {
		var page []item
		if err := c.G.Get(ctx, u, time.Hour, &page); err != nil {
			return 0, err
		}
		for _, it := range page {
			if e, ok := it.entity(); ok && (limit <= 0 || len(out) < limit) {
				out = append(out, e)
			}
		}
		return len(page), nil
	}, func() bool { return limit <= 0 || len(out) < limit })
	return out, err
}

// List returns the movies and series of a public user list.
func (c *Client) List(ctx context.Context, user, slug string) ([]core.Entity, error) {
	return c.items(ctx, "/users/"+url.PathEscape(user)+"/lists/"+url.PathEscape(slug)+"/items", pageSize, 0)
}

// Watchlist returns the movies and series of a public watchlist.
func (c *Client) Watchlist(ctx context.Context, user string) ([]core.Entity, error) {
	return c.items(ctx, "/users/"+url.PathEscape(user)+"/watchlist", pageSize, 0)
}

func chartPath(kind core.MediaKind, chart string) string {
	if kind == core.KindTV {
		return "/shows/" + chart
	}
	return "/movies/" + chart
}

func sizeFor(limit int) (size, total int) {
	if limit <= 0 {
		limit = pageSize
	}
	return min(limit, pageSize), min(limit, pageSize*maxPages)
}

// Popular returns up to limit popular movies or series (0 = 100).
func (c *Client) Popular(ctx context.Context, kind core.MediaKind, limit int) ([]core.Entity, error) {
	size, total := sizeFor(limit)
	var out []core.Entity
	err := c.pages(chartPath(kind, "popular"), size, func(u string) (int, error) {
		var page []media
		if err := c.G.Get(ctx, u, time.Hour, &page); err != nil {
			return 0, err
		}
		for _, m := range page {
			if len(out) < total {
				out = append(out, m.entity(kind))
			}
		}
		return len(page), nil
	}, func() bool { return len(out) < total })
	return out, err
}

// Trending returns up to limit trending movies or series (0 = 100).
func (c *Client) Trending(ctx context.Context, kind core.MediaKind, limit int) ([]core.Entity, error) {
	size, total := sizeFor(limit)
	return c.items(ctx, chartPath(kind, "trending"), size, total)
}
