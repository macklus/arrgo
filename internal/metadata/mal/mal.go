// Package mal resolves anime series and films with the MyAnimeList API v2.
package mal

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/metadata"
)

// DefaultURL is the MyAnimeList API v2.
const DefaultURL = "https://api.myanimelist.net/v2"

// Info describes the provider for Settings → Providers.
var Info = metadata.Info{
	Name:      "mal",
	Label:     "MyAnimeList",
	Kinds:     []core.MediaKind{core.KindTV, core.KindMovie},
	Role:      metadata.RoleSearch,
	About:     "Finds anime series and films on MyAnimeList, with English and Japanese titles, synonyms and episode counts.",
	SignupURL: "https://myanimelist.net/apiconfig",
	Terms:     "Needs a free Client ID (API v2, read-only public data). The MAL API licence allows non-commercial use only and asks for attribution; no published rate limit, arrgo sends at most one call per second.",
	Fields: []metadata.Field{{Name: "client_id", Label: "Client ID", Required: true, Secret: true,
		Help: "Create an app in MyAnimeList → Account settings → API (type \"other\") and paste its Client ID."}},
}

// Client is the MyAnimeList provider (anime).
type Client struct {
	BaseURL string
	G       *metadata.JSONGetter
	cred    metadata.Creds
}

// New returns a client sending the Client ID in X-MAL-CLIENT-ID, read from cred on every call.
func New(base string, cache metadata.Cache, cred metadata.Creds) *Client {
	if base == "" {
		base = DefaultURL
	}
	c := &Client{BaseURL: strings.TrimRight(base, "/"), cred: cred}
	c.G = &metadata.JSONGetter{Name: Info.Name, Cache: cache, Interval: time.Second, Auth: c.auth}
	return c
}

var (
	_ core.MetadataProvider = (*Client)(nil)
	_ core.IDKeyer          = (*Client)(nil)
)

func (c *Client) Name() string            { return Info.Name }
func (c *Client) Kinds() []core.MediaKind { return Info.Kinds }
func (c *Client) IDKey() string           { return Info.Name }

func (c *Client) clientID() string {
	if c.cred == nil {
		return ""
	}
	return strings.TrimSpace(c.cred("client_id"))
}

func (c *Client) auth(r *http.Request) { r.Header.Set("X-MAL-CLIENT-ID", c.clientID()) }

const fields = "id,title,main_picture,alternative_titles,start_date,synopsis,media_type,status,genres,num_episodes,average_episode_duration"

type anime struct {
	ID          int64  `json:"id"`
	Title       string `json:"title"`
	MainPicture struct {
		Medium string `json:"medium"`
		Large  string `json:"large"`
	} `json:"main_picture"`
	AlternativeTitles struct {
		Synonyms []string `json:"synonyms"`
		En       string   `json:"en"`
		Ja       string   `json:"ja"`
	} `json:"alternative_titles"`
	StartDate   string `json:"start_date"` // "2004", "2004-10" or "2004-10-05"
	Synopsis    string `json:"synopsis"`
	MediaType   string `json:"media_type"`
	Status      string `json:"status"`
	NumEpisodes int    `json:"num_episodes"`
	AvgDuration int    `json:"average_episode_duration"` // seconds
	Genres      []struct {
		Name string `json:"name"`
	} `json:"genres"`
}

func kindOf(mediaType string) core.MediaKind {
	if mediaType == "movie" {
		return core.KindMovie
	}
	return core.KindTV
}

var statuses = map[string]string{"finished_airing": "Ended", "currently_airing": "Continuing", "not_yet_aired": "Upcoming"}

func (a anime) entity() core.Entity {
	e := core.Entity{Kind: kindOf(a.MediaType), Title: a.Title, Overview: strings.TrimSpace(a.Synopsis),
		IDs: map[string]string{Info.Name: strconv.FormatInt(a.ID, 10)}, Extra: map[string]string{}}
	if len(a.StartDate) >= 4 {
		e.Year, _ = strconv.Atoi(a.StartDate[:4])
	}
	if len(a.StartDate) == 10 {
		if e.Kind == core.KindMovie {
			e.Extra["release_date"] = a.StartDate
		} else {
			e.Extra["air_date"] = a.StartDate
		}
	}
	if a.AlternativeTitles.Ja != "" {
		e.Extra["original_title"] = a.AlternativeTitles.Ja
	}
	seen := map[string]bool{a.Title: true}
	var alts []string
	for _, t := range append([]string{a.AlternativeTitles.En, a.AlternativeTitles.Ja}, a.AlternativeTitles.Synonyms...) {
		if t != "" && !seen[t] {
			seen[t] = true
			alts = append(alts, t)
		}
	}
	if len(alts) > 0 {
		e.Extra["alt_titles"] = strings.Join(alts, "|")
	}
	if s := statuses[a.Status]; s != "" {
		e.Extra["status"] = s
	}
	if a.AvgDuration > 0 {
		e.Extra["runtime"] = strconv.Itoa((a.AvgDuration + 30) / 60)
	}
	var genres []string
	for _, g := range a.Genres {
		genres = append(genres, g.Name)
	}
	if len(genres) > 0 {
		e.Extra["genres"] = strings.Join(genres, ", ")
	}
	if p := a.MainPicture.Large; p != "" {
		e.ImageRefs = map[string]string{"poster": p}
	} else if a.MainPicture.Medium != "" {
		e.ImageRefs = map[string]string{"poster": a.MainPicture.Medium}
	}
	return e
}

// Lookup searches anime by title; films are KindMovie, every other media type KindTV.
func (c *Client) Lookup(ctx context.Context, q core.Query) ([]core.Entity, error) {
	if c.clientID() == "" {
		return nil, metadata.ErrNotConfigured
	}
	var res struct {
		Data []struct {
			Node anime `json:"node"`
		} `json:"data"`
	}
	u := c.BaseURL + "/anime?limit=20&nsfw=false&fields=" + fields + "&q=" + url.QueryEscape(strings.TrimSpace(q.Text))
	if err := c.G.Get(ctx, u, 24*time.Hour, &res); err != nil {
		return nil, err
	}
	var out []core.Entity
	for _, d := range res.Data {
		e := d.Node.entity()
		if q.Kind != "" && e.Kind != q.Kind || q.Year > 0 && e.Year > 0 && e.Year != q.Year {
			continue
		}
		out = append(out, e)
	}
	return out, nil
}

// Get returns one anime. The API only gives the episode count, so a series gets numbered
// episodes 1..N in season 1 (titles empty) when the count is known.
func (c *Client) Get(ctx context.Context, _ core.MediaKind, id string) (*core.Entity, error) {
	if c.clientID() == "" {
		return nil, metadata.ErrNotConfigured
	}
	if _, err := strconv.ParseInt(id, 10, 64); err != nil {
		return nil, fmt.Errorf("mal: bad id %q: %w", id, core.ErrNotFound)
	}
	var a anime
	if err := c.G.Get(ctx, c.BaseURL+"/anime/"+id+"?fields="+fields, 7*24*time.Hour, &a); err != nil {
		return nil, err
	}
	e := a.entity()
	if e.Kind == core.KindTV {
		for i := 1; i <= a.NumEpisodes; i++ {
			e.Children = append(e.Children, core.Entity{Kind: core.KindTV, Season: 1, Episode: i,
				Extra: map[string]string{"absolute": strconv.Itoa(i)}})
		}
	}
	return &e, nil
}
