// Package omdb enriches movies and series with ratings, age certificate and awards from the
// OMDb API (IMDb, Rotten Tomatoes and Metacritic scores).
package omdb

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/metadata"
)

// DefaultURL is the OMDb API.
const DefaultURL = "https://www.omdbapi.com/"

// Info describes the provider for Settings → Providers.
var Info = metadata.Info{
	Name:      "omdb",
	Label:     "OMDb",
	Kinds:     []core.MediaKind{core.KindMovie, core.KindTV},
	Role:      metadata.RoleEnrich,
	About:     "Adds IMDb, Rotten Tomatoes and Metacritic ratings, the age certificate and awards to movies and series that have an IMDb id.",
	SignupURL: "https://www.omdbapi.com/apikey.aspx",
	Terms:     "The free key allows 1,000 requests per day. Data is licensed CC BY-NC 4.0 (non-commercial use).",
	Fields: []metadata.Field{
		{Name: "api_key", Label: "API key", Help: "The key OMDb emails you after signing up", Secret: true, Required: true},
	},
}

// Client is the OMDb enricher.
type Client struct {
	BaseURL string
	G       *metadata.JSONGetter
	cred    metadata.Creds
}

// New returns an OMDb client; cred is read on every call.
func New(base string, cache metadata.Cache, cred metadata.Creds) *Client {
	if base == "" {
		base = DefaultURL
	}
	c := &Client{BaseURL: base, cred: cred}
	c.G = &metadata.JSONGetter{Name: Info.Name, Cache: cache, Interval: 100 * time.Millisecond, Auth: c.auth, Check: checkBody}
	return c
}

func (c *Client) key() string {
	if c.cred == nil {
		return ""
	}
	return c.cred("api_key")
}

// auth adds the apikey query parameter (outside the cache key).
func (c *Client) auth(r *http.Request) {
	q := r.URL.Query()
	q.Set("apikey", c.key())
	r.URL.RawQuery = q.Encode()
}

var _ core.Enricher = (*Client)(nil)

func (c *Client) Name() string { return Info.Name }

func (c *Client) Kinds() []core.MediaKind { return Info.Kinds }

type answer struct {
	Response   string `json:"Response"`
	Error      string `json:"Error"`
	Rated      string `json:"Rated"`
	Plot       string `json:"Plot"`
	Awards     string `json:"Awards"`
	Poster     string `json:"Poster"`
	Metascore  string `json:"Metascore"`
	IMDbRating string `json:"imdbRating"`
	IMDbVotes  string `json:"imdbVotes"`
	Ratings    []struct {
		Source string `json:"Source"`
		Value  string `json:"Value"`
	} `json:"Ratings"`
}

// val drops OMDb's "N/A" placeholder.
func val(s string) string {
	s = strings.TrimSpace(s)
	if s == "N/A" {
		return ""
	}
	return s
}

func digits(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// Enrich fills missing ratings, certificate, awards, poster and overview by IMDb id.
func (c *Client) Enrich(ctx context.Context, e *core.Entity) error {
	if c.key() == "" {
		return metadata.ErrNotConfigured
	}
	id := e.IDs["imdb"]
	if id == "" {
		return nil
	}
	var a answer
	u := c.BaseURL + "?i=" + url.QueryEscape(id)
	if err := c.G.Get(ctx, u, 24*time.Hour, &a); err != nil {
		if errors.Is(err, core.ErrNotFound) {
			return nil
		}
		return err
	}
	if a.Response == "False" {
		return nil // not found (other errors are returned by checkBody)
	}
	extra := map[string]string{
		"rating_imdb":       val(a.IMDbRating),
		"imdb_votes":        digits(val(a.IMDbVotes)),
		"rating_metacritic": val(a.Metascore),
		"rated":             val(a.Rated),
		"awards":            val(a.Awards),
	}
	for _, r := range a.Ratings {
		switch r.Source {
		case "Rotten Tomatoes":
			extra["rating_rt"] = val(r.Value)
		case "Metacritic":
			if extra["rating_metacritic"] == "" {
				extra["rating_metacritic"] = strings.TrimSuffix(val(r.Value), "/100")
			}
		}
	}
	metadata.Fill(e, nil, map[string]string{"poster": val(a.Poster)}, extra)
	if e.Overview == "" {
		e.Overview = val(a.Plot)
	}
	return nil
}

// notFound are the OMDb answers that only mean "nothing to fill": they may be cached.
var notFound = map[string]bool{"Movie not found!": true, "Series not found!": true, "Incorrect IMDb ID.": true}

// checkBody returns OMDb's errors sent with HTTP 200 ("Invalid API key!", "Request limit
// reached!") so they are not cached.
func checkBody(b []byte) error {
	var r struct {
		Response, Error string
	}
	if json.Unmarshal(b, &r) == nil && r.Response == "False" && !notFound[r.Error] {
		return fmt.Errorf("omdb: %s", r.Error)
	}
	return nil
}
