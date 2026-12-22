// Package deezer resolves albums with the public Deezer API (no key needed).
package deezer

import (
	"bytes"
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/macklus/arrgo/internal/catalog"
	"github.com/macklus/arrgo/internal/core"
)

// DefaultURL is the Deezer API.
const DefaultURL = "https://api.deezer.com"

// Info describes the provider in Settings → Metadata providers.
var Info = catalog.Info{
	Name:  "deezer",
	Label: "Deezer",
	Kinds: []core.MediaKind{core.KindMusic},
	Role:  catalog.RoleSearch,
	About: "Finds albums in the Deezer catalogue without a key: large covers, release date, record type, label, genres and track count.",
	Terms: "No key needed. Deezer allows 50 requests per 5 seconds; the API is for non-commercial use under the Deezer API Terms of Use.",
}

// Client is the Deezer provider (albums).
type Client struct {
	BaseURL string
	G       *catalog.JSONGetter
}

// New returns a client spacing calls well under Deezer's 50 requests per 5 seconds. cred
// is unused: Deezer's public endpoints need no key.
func New(base string, cache catalog.Cache, _ catalog.Creds) *Client {
	if base == "" {
		base = DefaultURL
	}
	var cc catalog.Cache
	if cache != nil {
		cc = okCache{cache}
	}
	return &Client{BaseURL: strings.TrimRight(base, "/"), G: &catalog.JSONGetter{Name: Info.Name, Cache: cc, Interval: 150 * time.Millisecond}}
}

// okCache does not keep Deezer's errors, which come with HTTP 200 (a quota error must not
// be cached for a day).
type okCache struct{ catalog.Cache }

func (c okCache) Put(ctx context.Context, key string, body []byte, ttl time.Duration) error {
	if bytes.HasPrefix(bytes.TrimSpace(body), []byte(`{"error"`)) {
		return nil
	}
	return c.Cache.Put(ctx, key, body, ttl)
}

var (
	_ core.MetadataProvider = (*Client)(nil)
	_ core.IDKeyer          = (*Client)(nil)
)

func (c *Client) Name() string            { return Info.Name }
func (c *Client) Kinds() []core.MediaKind { return Info.Kinds }
func (c *Client) IDKey() string           { return Info.Name }

type apiError struct {
	Type    string `json:"type"`
	Message string `json:"message"`
	Code    int    `json:"code"`
}

func (e *apiError) err() error {
	switch {
	case e == nil:
		return nil
	case e.Code == 800: // no data
		return fmt.Errorf("%s: %w", Info.Name, core.ErrNotFound)
	case e.Code == 4: // quota exceeded
		return &core.RetryAfterError{After: 5 * time.Second, Err: fmt.Errorf("%s: rate limited", Info.Name)}
	}
	return fmt.Errorf("%s: %s (%d)", Info.Name, e.Message, e.Code)
}

type album struct {
	ID          int64  `json:"id"`
	Title       string `json:"title"`
	CoverXL     string `json:"cover_xl"`
	CoverBig    string `json:"cover_big"`
	Label       string `json:"label"`
	NbTracks    int    `json:"nb_tracks"`
	ReleaseDate string `json:"release_date"`
	RecordType  string `json:"record_type"`
	Genres      struct {
		Data []struct {
			Name string `json:"name"`
		} `json:"data"`
	} `json:"genres"`
	Artist struct {
		Name string `json:"name"`
	} `json:"artist"`
	Error *apiError `json:"error"`
}

var types = map[string]string{"album": "Album", "ep": "EP", "single": "Single", "compile": "Compilation"}

func (a album) entity() core.Entity {
	e := core.Entity{Kind: core.KindMusic, Title: a.Title, IDs: map[string]string{Info.Name: strconv.FormatInt(a.ID, 10)}, Extra: map[string]string{}}
	if len(a.ReleaseDate) >= 4 {
		e.Year, _ = strconv.Atoi(a.ReleaseDate[:4])
	}
	if a.Artist.Name != "" {
		e.Extra["artist"] = a.Artist.Name
	}
	if t := types[strings.ToLower(a.RecordType)]; t != "" {
		e.Extra["type"] = t
	}
	if a.NbTracks > 0 {
		e.Extra["tracks"] = strconv.Itoa(a.NbTracks)
	}
	if a.Label != "" {
		e.Extra["label"] = a.Label
	}
	var genres []string
	for _, g := range a.Genres.Data {
		if g.Name != "" {
			genres = append(genres, g.Name)
		}
	}
	if len(genres) > 0 {
		e.Extra["genres"] = strings.Join(genres, ", ")
	}
	if cover := a.CoverXL; cover != "" || a.CoverBig != "" {
		if cover == "" {
			cover = a.CoverBig
		}
		e.ImageRefs = map[string]string{"poster": cover}
	}
	return e
}

// Lookup searches albums; "Artist - Album" uses Deezer's advanced search on both fields.
func (c *Client) Lookup(ctx context.Context, q core.Query) ([]core.Entity, error) {
	query := strings.TrimSpace(q.Text)
	if artist, title, ok := strings.Cut(query, " - "); ok {
		query = fmt.Sprintf(`artist:"%s" album:"%s"`, strings.TrimSpace(artist), strings.TrimSpace(title))
	}
	var res struct {
		Data  []album   `json:"data"`
		Error *apiError `json:"error"`
	}
	if err := c.G.Get(ctx, c.BaseURL+"/search/album?limit=20&q="+url.QueryEscape(query), 24*time.Hour, &res); err != nil {
		return nil, err
	}
	if err := res.Error.err(); err != nil {
		return nil, err
	}
	out := make([]core.Entity, 0, len(res.Data))
	for _, a := range res.Data {
		out = append(out, a.entity())
	}
	return out, nil
}

// Get returns one album with its release date, genres and label.
func (c *Client) Get(ctx context.Context, _ core.MediaKind, id string) (*core.Entity, error) {
	if _, err := strconv.ParseInt(id, 10, 64); err != nil {
		return nil, fmt.Errorf("%s: %w", Info.Name, core.ErrNotFound)
	}
	var a album
	if err := c.G.Get(ctx, c.BaseURL+"/album/"+id, 7*24*time.Hour, &a); err != nil {
		return nil, err
	}
	if err := a.Error.err(); err != nil {
		return nil, err
	}
	e := a.entity()
	return &e, nil
}
