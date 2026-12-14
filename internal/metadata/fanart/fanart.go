// Package fanart enriches movies, series and albums with artwork from Fanart.tv (posters,
// backgrounds, logos, clear art, banners and thumbs).
package fanart

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/metadata"
)

// DefaultURL is the Fanart.tv v3 web service.
const DefaultURL = "https://webservice.fanart.tv/v3"

// Info describes the provider for Settings → Providers.
var Info = metadata.Info{
	Name:      "fanart",
	Label:     "Fanart.tv",
	Kinds:     []core.MediaKind{core.KindMovie, core.KindTV, core.KindMusic},
	Role:      metadata.RoleEnrich,
	About:     "Adds community artwork: posters, backgrounds, logos, clear art, banners and thumbs for movies and series, and covers, disc art and artist backgrounds for albums.",
	SignupURL: "https://fanart.tv/get-an-api-key/",
	Terms:     "Free personal API key. Newly uploaded images reach personal keys after a short delay; artwork is user contributed and should be credited to Fanart.tv.",
	Fields: []metadata.Field{
		{Name: "api_key", Label: "API key", Help: "Your personal API key from fanart.tv", Secret: true, Required: true},
	},
}

// Client is the Fanart.tv enricher.
type Client struct {
	BaseURL string
	G       *metadata.JSONGetter
	cred    metadata.Creds
}

// New returns a Fanart.tv client; cred is read on every call.
func New(base string, cache metadata.Cache, cred metadata.Creds) *Client {
	if base == "" {
		base = DefaultURL
	}
	c := &Client{BaseURL: strings.TrimRight(base, "/"), cred: cred}
	c.G = &metadata.JSONGetter{Name: Info.Name, Cache: cache, Interval: 250 * time.Millisecond, Auth: c.auth}
	return c
}

func (c *Client) key() string {
	if c.cred == nil {
		return ""
	}
	return c.cred("api_key")
}

// auth adds the key as the api_key query parameter (outside the cache key).
func (c *Client) auth(r *http.Request) {
	q := r.URL.Query()
	q.Set("api_key", c.key())
	r.URL.RawQuery = q.Encode()
}

var _ core.Enricher = (*Client)(nil)

func (c *Client) Name() string { return Info.Name }

func (c *Client) Kinds() []core.MediaKind { return Info.Kinds }

// image is one artwork entry; likes comes as a string.
type image struct {
	URL   string `json:"url"`
	Lang  string `json:"lang"`
	Likes string `json:"likes"`
}

type images map[string][]image

// best returns the URL of the most liked image of the first non-empty type, preferring
// English or language-neutral images.
func (im images) best(types ...string) string {
	for _, t := range types {
		bestURL, bestTier, bestLikes := "", -1, -1
		for _, i := range im[t] {
			if i.URL == "" {
				continue
			}
			tier := 0
			if i.Lang == "en" || i.Lang == "" || i.Lang == "00" {
				tier = 1
			}
			likes, _ := strconv.Atoi(i.Likes)
			if tier > bestTier || (tier == bestTier && likes > bestLikes) {
				bestURL, bestTier, bestLikes = i.URL, tier, likes
			}
		}
		if bestURL != "" {
			return bestURL
		}
	}
	return ""
}

func (c *Client) fetch(ctx context.Context, path string) (response, error) {
	var r response
	err := c.G.Get(ctx, c.BaseURL+path, 7*24*time.Hour, &r)
	return r, err
}

// response is a Fanart.tv answer: image lists by type, plus names, ids and albums.
type response map[string]json.RawMessage

// images returns the image lists of the response; non-list keys are skipped.
func (r response) images() images {
	out := images{}
	for k, raw := range r {
		var list []image
		if json.Unmarshal(raw, &list) == nil && len(list) > 0 {
			out[k] = list
		}
	}
	return out
}

// albums returns the image lists of each album (release group) of a music response.
func (r response) albums() map[string]images {
	var m map[string]response
	_ = json.Unmarshal(r["albums"], &m)
	out := map[string]images{}
	for id, a := range m {
		out[id] = a.images()
	}
	return out
}

// Enrich fills missing artwork. Movies are looked up by TMDB or IMDb id, series by TVDB id
// and albums by release-group mbid and/or Extra["artist_mbid"].
func (c *Client) Enrich(ctx context.Context, e *core.Entity) error {
	if c.key() == "" {
		return metadata.ErrNotConfigured
	}
	var err error
	switch e.Kind {
	case core.KindMovie:
		err = c.movie(ctx, e)
	case core.KindTV:
		err = c.tv(ctx, e)
	case core.KindMusic:
		err = c.music(ctx, e)
	}
	if errors.Is(err, core.ErrNotFound) {
		return nil
	}
	return err
}

func (c *Client) movie(ctx context.Context, e *core.Entity) error {
	id := e.IDs["tmdb"]
	if id == "" {
		id = e.IDs["imdb"]
	}
	if id == "" {
		return nil
	}
	r, err := c.fetch(ctx, "/movies/"+url.PathEscape(id))
	if err != nil {
		return err
	}
	im := r.images()
	metadata.Fill(e, nil, map[string]string{
		"poster":   im.best("movieposter"),
		"fanart":   im.best("moviebackground"),
		"logo":     im.best("hdmovielogo", "movielogo"),
		"clearart": im.best("hdmovieclearart", "movieart"),
		"banner":   im.best("moviebanner"),
		"thumb":    im.best("moviethumb"),
	}, nil)
	return nil
}

func (c *Client) tv(ctx context.Context, e *core.Entity) error {
	id := e.IDs["tvdb"]
	if id == "" {
		return nil
	}
	r, err := c.fetch(ctx, "/tv/"+url.PathEscape(id))
	if err != nil {
		return err
	}
	im := r.images()
	metadata.Fill(e, nil, map[string]string{
		"poster":   im.best("tvposter"),
		"fanart":   im.best("showbackground"),
		"logo":     im.best("hdtvlogo", "clearlogo"),
		"clearart": im.best("hdclearart", "clearart"),
		"banner":   im.best("tvbanner"),
		"thumb":    im.best("tvthumb"),
	}, nil)
	return nil
}

func (c *Client) music(ctx context.Context, e *core.Entity) error {
	mbid, artist := e.IDs["mbid"], e.Extra["artist_mbid"]
	if mbid == "" && artist == "" {
		return nil
	}
	var album images
	if artist != "" {
		r, err := c.fetch(ctx, "/music/"+url.PathEscape(artist))
		if err != nil && !errors.Is(err, core.ErrNotFound) {
			return err
		}
		im := r.images()
		metadata.Fill(e, nil, map[string]string{
			"fanart": im.best("artistbackground"),
			"logo":   im.best("hdmusiclogo", "musiclogo"),
			"banner": im.best("musicbanner"),
			"thumb":  im.best("artistthumb"),
		}, nil)
		album = r.albums()[mbid]
	}
	if mbid != "" && album == nil {
		r, err := c.fetch(ctx, "/music/albums/"+url.PathEscape(mbid))
		if err != nil {
			return err
		}
		album = r.albums()[mbid]
	}
	metadata.Fill(e, nil, map[string]string{
		"poster":   album.best("albumcover"),
		"clearart": album.best("cdart"),
	}, nil)
	return nil
}
