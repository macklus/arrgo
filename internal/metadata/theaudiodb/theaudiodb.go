// Package theaudiodb enriches albums with TheAudioDB artwork (cover, CD art, artist
// fanart), description and genres.
package theaudiodb

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/metadata"
)

// DefaultURL is TheAudioDB v1 JSON API; the key goes as the next path segment.
const DefaultURL = "https://www.theaudiodb.com/api/v1/json"

// Info describes the provider in Settings → Providers.
var Info = metadata.Info{
	Name:      "theaudiodb",
	Label:     "TheAudioDB",
	Kinds:     []core.MediaKind{core.KindMusic},
	Role:      metadata.RoleEnrich,
	About:     "Adds album artwork (cover, CD art), the artist's fanart, an album description and genres from TheAudioDB.",
	SignupURL: "https://www.theaudiodb.com/pricing",
	Terms:     "The free key allows 30 requests per minute; premium keys (Patreon) allow more. Artwork is community submitted.",
	Fields: []metadata.Field{{
		Name:     "api_key",
		Label:    "API key",
		Help:     `Your premium key from your TheAudioDB profile, or the public test key "123" (30 requests per minute).`,
		Secret:   true,
		Required: true,
	}},
}

// keyMarker stands for the key in request paths; Auth swaps it so the key stays out of the
// cache keys.
const keyMarker = "_key_"

// Client is TheAudioDB enricher (albums).
type Client struct {
	BaseURL string
	G       *metadata.JSONGetter
	cred    metadata.Creds
}

// New returns an enricher honouring the free limit of 30 requests per minute.
func New(base string, cache metadata.Cache, cred metadata.Creds) *Client {
	if base == "" {
		base = DefaultURL
	}
	c := &Client{BaseURL: strings.TrimRight(base, "/"), cred: cred}
	c.G = &metadata.JSONGetter{Name: Info.Name, Cache: cache, Interval: 2 * time.Second, Auth: func(r *http.Request) {
		r.URL.Path = strings.Replace(r.URL.Path, "/"+keyMarker+"/", "/"+url.PathEscape(c.cred("api_key"))+"/", 1)
		r.URL.RawPath = ""
	}}
	return c
}

var _ core.Enricher = (*Client)(nil)

func (c *Client) Name() string            { return Info.Name }
func (c *Client) Kinds() []core.MediaKind { return Info.Kinds }

type album struct {
	StrAlbumThumb      string `json:"strAlbumThumb"`
	StrAlbumCDart      string `json:"strAlbumCDart"`
	StrDescriptionEN   string `json:"strDescriptionEN"`
	StrGenre           string `json:"strGenre"`
	StrStyle           string `json:"strStyle"`
	StrLabel           string `json:"strLabel"`
	StrMusicBrainzID   string `json:"strMusicBrainzID"`
	StrMusicBrainzArID string `json:"strMusicBrainzArtistID"`
}

func (c *Client) url(endpoint string, v url.Values) string {
	return c.BaseURL + "/" + keyMarker + "/" + endpoint + "?" + v.Encode()
}

// Enrich looks the album up by its MusicBrainz release-group id, else by artist and title,
// and fills what is missing. The artist's fanart costs one more call, made only when the
// entity has no fanart yet.
func (c *Client) Enrich(ctx context.Context, e *core.Entity) error {
	var u string
	switch {
	case e.IDs["mbid"] != "":
		u = c.url("album-mb.php", url.Values{"i": {e.IDs["mbid"]}})
	case e.Extra["artist"] != "" && e.Title != "":
		u = c.url("searchalbum.php", url.Values{"s": {e.Extra["artist"]}, "a": {e.Title}})
	default:
		return nil
	}
	if c.cred == nil || c.cred("api_key") == "" {
		return metadata.ErrNotConfigured
	}
	var res struct {
		Album []album `json:"album"`
	}
	if err := c.G.Get(ctx, u, 7*24*time.Hour, &res); err != nil {
		if errors.Is(err, core.ErrNotFound) {
			return nil
		}
		return err
	}
	if len(res.Album) == 0 {
		return nil
	}
	a := res.Album[0]
	var genres []string
	for _, g := range []string{a.StrGenre, a.StrStyle} {
		if g = strings.TrimSpace(g); g != "" && (len(genres) == 0 || !strings.EqualFold(genres[0], g)) {
			genres = append(genres, g)
		}
	}
	images := map[string]string{"poster": a.StrAlbumThumb, "clearart": a.StrAlbumCDart}
	if a.StrAlbumThumb != "" {
		images["thumb"] = a.StrAlbumThumb + "/small" // TheAudioDB serves resized artwork with /small and /medium
	}
	extra := map[string]string{"bio": strings.TrimSpace(a.StrDescriptionEN), "genres": strings.Join(genres, ", "), "label": a.StrLabel}
	ids := map[string]string{"mbid": a.StrMusicBrainzID}
	metadata.Fill(e, ids, images, extra)

	artistID := e.Extra["artist_mbid"]
	if artistID == "" {
		artistID = a.StrMusicBrainzArID
	}
	if e.ImageRefs["fanart"] == "" && artistID != "" {
		var ar struct {
			Artists []struct {
				Fanart string `json:"strArtistFanart"`
			} `json:"artists"`
		}
		if err := c.G.Get(ctx, c.url("artist-mb.php", url.Values{"i": {artistID}}), 7*24*time.Hour, &ar); err == nil && len(ar.Artists) > 0 {
			metadata.Fill(e, nil, map[string]string{"fanart": ar.Artists[0].Fanart}, nil)
		}
	}
	return nil
}
