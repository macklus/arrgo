// Package tvmaze resolves TV series and their episodes with the public TVmaze API.
package tvmaze

import (
	"context"
	"html"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/macklus/arrgo/internal/catalog"
	"github.com/macklus/arrgo/internal/core"
)

// DefaultURL is the TVmaze API.
const DefaultURL = "https://api.tvmaze.com"

// Info describes the provider for Settings → Metadata providers.
var Info = catalog.Info{
	Name:  "tvmaze",
	Label: "TVmaze",
	Kinds: []core.MediaKind{core.KindTV},
	Role:  catalog.RoleSearch,
	About: "Finds TV series and their full episode lists without an API key, with IMDb and TheTVDB ids.",
	Terms: "Free, no key. About 20 calls every 10 seconds per IP. Data is CC BY-SA 4.0: credit TVmaze (a link back) when showing it.",
}

// Client is the TVmaze provider (TV series).
type Client struct {
	BaseURL string
	G       *catalog.JSONGetter
}

// New returns a client that stays under TVmaze's per-IP limit (20 calls / 10 s). TVmaze needs
// no credentials, so cred is unused.
func New(base string, cache catalog.Cache, _ catalog.Creds) *Client {
	if base == "" {
		base = DefaultURL
	}
	return &Client{BaseURL: strings.TrimRight(base, "/"),
		G: &catalog.JSONGetter{Name: Info.Name, Cache: cache, Interval: catalog.Below(2)}} // 20 calls every 10 s
}

var (
	_ core.MetadataProvider = (*Client)(nil)
	_ core.IDKeyer          = (*Client)(nil)
)

func (c *Client) Name() string            { return Info.Name }
func (c *Client) Kinds() []core.MediaKind { return Info.Kinds }
func (c *Client) IDKey() string           { return Info.Name }

type show struct {
	ID        int64    `json:"id"`
	Name      string   `json:"name"`
	Language  string   `json:"language"`
	Genres    []string `json:"genres"`
	Status    string   `json:"status"`
	Runtime   int      `json:"runtime"`
	Weight    float64  `json:"weight"` // TVmaze's popularity, 0-100
	AvgRun    int      `json:"averageRuntime"`
	Premiered string   `json:"premiered"`
	Summary   string   `json:"summary"`
	Externals struct {
		TheTVDB *int64 `json:"thetvdb"`
		IMDb    string `json:"imdb"`
	} `json:"externals"`
	Image *struct {
		Medium   string `json:"medium"`
		Original string `json:"original"`
	} `json:"image"`
	Embedded struct {
		Episodes []episode `json:"episodes"`
	} `json:"_embedded"`
}

type episode struct {
	Name    string `json:"name"`
	Season  int    `json:"season"`
	Number  *int   `json:"number"`
	Airdate string `json:"airdate"`
	Summary string `json:"summary"`
}

var tagRE = regexp.MustCompile(`<[^>]*>`)

// plain turns TVmaze's HTML summaries into text.
func plain(s string) string {
	return strings.TrimSpace(html.UnescapeString(tagRE.ReplaceAllString(s, "")))
}

func year(date string) int {
	if len(date) < 4 {
		return 0
	}
	y, _ := strconv.Atoi(date[:4])
	return y
}

func (s show) entity() core.Entity {
	e := core.Entity{Kind: core.KindTV, Title: s.Name, Year: year(s.Premiered), Overview: plain(s.Summary),
		IDs: map[string]string{Info.Name: strconv.FormatInt(s.ID, 10)}, Extra: map[string]string{}}
	if s.Externals.IMDb != "" {
		e.IDs["imdb"] = s.Externals.IMDb
	}
	if s.Externals.TheTVDB != nil && *s.Externals.TheTVDB > 0 {
		e.IDs["tvdb"] = strconv.FormatInt(*s.Externals.TheTVDB, 10)
	}
	if s.Image != nil {
		poster := s.Image.Original
		if poster == "" {
			poster = s.Image.Medium
		}
		if poster != "" {
			e.ImageRefs = map[string]string{"poster": poster}
		}
	}
	switch s.Status {
	case "Running":
		e.Extra["status"] = "Continuing"
	case "":
	default:
		e.Extra["status"] = s.Status
	}
	if rt := max(s.Runtime, s.AvgRun); rt > 0 {
		e.Extra["runtime"] = strconv.Itoa(rt)
	}
	if len(s.Genres) > 0 {
		e.Extra["genres"] = strings.Join(s.Genres, ", ")
	}
	if s.Premiered != "" {
		e.Extra["air_date"] = s.Premiered
	}
	if s.Language != "" {
		e.Extra["language"] = s.Language
	}
	return e
}

// Lookup searches series by name. "imdb:tt…" or "tvdb:<id>" look the series up by that id.
func (c *Client) Lookup(ctx context.Context, q core.Query) ([]core.Entity, error) {
	if q.Kind != "" && q.Kind != core.KindTV {
		return nil, nil
	}
	text := strings.TrimSpace(q.Text)
	for prefix, param := range map[string]string{"imdb:": "imdb", "tvdb:": "thetvdb"} {
		if id, ok := strings.CutPrefix(text, prefix); ok {
			var s show
			if err := c.G.Get(ctx, c.BaseURL+"/lookup/shows?"+param+"="+url.QueryEscape(strings.TrimSpace(id)), 24*time.Hour, &s); err != nil {
				return nil, err
			}
			return []core.Entity{s.entity()}, nil
		}
	}
	var res []struct {
		Show show `json:"show"`
	}
	if err := c.G.Get(ctx, c.BaseURL+"/search/shows?q="+url.QueryEscape(text), 24*time.Hour, &res); err != nil {
		return nil, err
	}
	out := make([]core.Entity, 0, len(res))
	for _, r := range res {
		if q.Year > 0 && r.Show.Premiered != "" && year(r.Show.Premiered) != q.Year {
			continue
		}
		out = append(out, r.Show.entity())
	}
	return out, nil
}

// Get returns one series with every episode (specials excluded) as Children.
func (c *Client) Get(ctx context.Context, _ core.MediaKind, id string) (*core.Entity, error) {
	var s show
	if err := c.G.Get(ctx, c.BaseURL+"/shows/"+url.PathEscape(id)+"?embed=episodes", 7*24*time.Hour, &s); err != nil {
		return nil, err
	}
	e := s.entity()
	abs := 0
	for _, ep := range s.Embedded.Episodes {
		if ep.Number == nil {
			continue // specials without a number
		}
		child := core.Entity{Kind: core.KindTV, Title: ep.Name, Season: ep.Season, Episode: *ep.Number,
			Overview: plain(ep.Summary), Year: year(ep.Airdate), Extra: map[string]string{}}
		if ep.Airdate != "" {
			child.Extra["air_date"] = ep.Airdate
		}
		if ep.Season > 0 {
			abs++
			child.Extra["absolute"] = strconv.Itoa(abs)
		}
		e.Children = append(e.Children, child)
	}
	return &e, nil
}

// IndexEntry is one show of TVmaze's full index, with its popularity.
type IndexEntry struct {
	Entity     core.Entity
	Popularity float64
}

// Index returns one page (250 shows, by id) of TVmaze's full show index, for a local copy.
// A page past the end answers core.ErrNotFound.
func (c *Client) Index(ctx context.Context, page int) ([]IndexEntry, error) {
	var shows []show
	if err := c.G.Get(ctx, c.BaseURL+"/shows?page="+strconv.Itoa(page), time.Hour, &shows); err != nil {
		return nil, err
	}
	out := make([]IndexEntry, 0, len(shows))
	for _, s := range shows {
		out = append(out, IndexEntry{Entity: s.entity(), Popularity: s.Weight})
	}
	return out, nil
}
