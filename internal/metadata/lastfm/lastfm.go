// Package lastfm enriches albums with Last.fm: top tags as genres, listener and play
// counts, the album summary and a cover when missing.
package lastfm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/metadata"
)

// DefaultURL is the Last.fm API.
const DefaultURL = "https://ws.audioscrobbler.com/2.0"

// Info describes the provider in Settings → Providers.
var Info = metadata.Info{
	Name:      "lastfm",
	Label:     "Last.fm",
	Kinds:     []core.MediaKind{core.KindMusic},
	Role:      metadata.RoleEnrich,
	About:     "Adds Last.fm's community tags as genres, listener and play counts, a short album summary and a cover when the album has none.",
	SignupURL: "https://www.last.fm/api/account/create",
	Terms:     "Free API key, non-commercial use only. No published rate limit: keep it to a few calls per second. Data should be credited to Last.fm.",
	Fields: []metadata.Field{{
		Name:     "api_key",
		Label:    "API key",
		Help:     "Create an API account on last.fm (any application name) and paste its API key; the shared secret is not needed.",
		Secret:   true,
		Required: true,
	}},
}

// Client is the Last.fm enricher (albums).
type Client struct {
	BaseURL string
	G       *metadata.JSONGetter
	cred    metadata.Creds
}

// New returns an enricher making at most four calls per second.
func New(base string, cache metadata.Cache, cred metadata.Creds) *Client {
	if base == "" {
		base = DefaultURL
	}
	var cc metadata.Cache
	if cache != nil {
		cc = okCache{cache}
	}
	c := &Client{BaseURL: strings.TrimRight(base, "/"), cred: cred}
	c.G = &metadata.JSONGetter{Name: Info.Name, Cache: cc, Interval: 250 * time.Millisecond, Auth: func(r *http.Request) {
		q := r.URL.Query()
		q.Set("api_key", c.cred("api_key"))
		r.URL.RawQuery = q.Encode()
	}}
	return c
}

// okCache does not keep Last.fm's errors, which may come with HTTP 200.
type okCache struct{ metadata.Cache }

func (c okCache) Put(ctx context.Context, key string, body []byte, ttl time.Duration) error {
	if bytes.HasPrefix(bytes.TrimSpace(body), []byte(`{"error"`)) {
		return nil
	}
	return c.Cache.Put(ctx, key, body, ttl)
}

var _ core.Enricher = (*Client)(nil)

func (c *Client) Name() string            { return Info.Name }
func (c *Client) Kinds() []core.MediaKind { return Info.Kinds }

type albumInfo struct {
	Album *struct {
		Listeners string `json:"listeners"`
		Playcount string `json:"playcount"`
		Image     []struct {
			URL  string `json:"#text"`
			Size string `json:"size"`
		} `json:"image"`
		Tags json.RawMessage `json:"tags"` // {"tag":[...]}, or "" when there are none
		Wiki struct {
			Summary string `json:"summary"`
		} `json:"wiki"`
	} `json:"album"`
	Error   int    `json:"error"`
	Message string `json:"message"`
}

// placeholder is the grey star Last.fm returns instead of a real cover.
const placeholder = "2a96cbd8b46e442fc41c2b86b821562f"

// Enrich looks the album up by artist and title (Last.fm album mbids are release ids, not
// release-group ids), else by mbid, and fills what is missing.
func (c *Client) Enrich(ctx context.Context, e *core.Entity) error {
	v := url.Values{"method": {"album.getinfo"}, "format": {"json"}, "autocorrect": {"1"}}
	switch {
	case e.Extra["artist"] != "" && e.Title != "":
		v.Set("artist", e.Extra["artist"])
		v.Set("album", e.Title)
	case e.IDs["mbid"] != "":
		v.Set("mbid", e.IDs["mbid"])
	default:
		return nil
	}
	if c.cred == nil || c.cred("api_key") == "" {
		return metadata.ErrNotConfigured
	}
	var res albumInfo
	if err := c.G.Get(ctx, c.BaseURL+"/?"+v.Encode(), 7*24*time.Hour, &res); err != nil {
		if errors.Is(err, core.ErrNotFound) {
			return nil
		}
		return err
	}
	switch res.Error {
	case 0:
	case 6: // not found
		return nil
	case 29:
		return &core.RetryAfterError{After: time.Minute, Err: fmt.Errorf("%s: rate limited", Info.Name)}
	default:
		return fmt.Errorf("%s: %s (%d)", Info.Name, res.Message, res.Error)
	}
	a := res.Album
	if a == nil {
		return nil
	}
	extra := map[string]string{"lastfm_listeners": positive(a.Listeners), "lastfm_playcount": positive(a.Playcount), "bio": plain(a.Wiki.Summary)}
	var tags struct {
		Tag []struct {
			Name string `json:"name"`
		} `json:"tag"`
	}
	if json.Unmarshal(a.Tags, &tags) == nil {
		var names []string
		for _, t := range tags.Tag {
			if t.Name != "" && len(names) < 5 {
				names = append(names, t.Name)
			}
		}
		extra["genres"] = strings.Join(names, ", ")
	}
	images := map[string]string{}
	for _, im := range a.Image { // smallest first: the last real one is the largest
		if im.URL != "" && !strings.Contains(im.URL, placeholder) {
			images["poster"] = im.URL
		}
	}
	metadata.Fill(e, nil, images, extra)
	return nil
}

func positive(s string) string {
	if s == "" || s == "0" {
		return ""
	}
	return s
}

var (
	readMore = regexp.MustCompile(`(?is)<a\b[^>]*>\s*Read more on Last\.fm\s*</a>\.?`)
	tag      = regexp.MustCompile(`<[^>]*>`)
)

// plain turns a wiki summary into plain text without the "Read more on Last.fm" link.
func plain(s string) string {
	s = readMore.ReplaceAllString(s, "")
	s = tag.ReplaceAllString(s, "")
	return strings.TrimSpace(html.UnescapeString(s))
}
