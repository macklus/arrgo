// Package musicbrainz resolves albums (release groups) with the MusicBrainz web service.
package musicbrainz

import (
	"context"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/metadata"
)

// DefaultURL is the MusicBrainz web service.
const DefaultURL = "https://musicbrainz.org/ws/2"

// Client is the MusicBrainz provider (albums).
type Client struct {
	BaseURL string
	G       *metadata.JSONGetter
}

// New returns a client honouring MusicBrainz's one request per second.
func New(base string, cache metadata.Cache) *Client {
	if base == "" {
		base = DefaultURL
	}
	return &Client{BaseURL: strings.TrimRight(base, "/"), G: &metadata.JSONGetter{Name: "musicbrainz", Cache: cache, Interval: time.Second}}
}

var _ core.MetadataProvider = (*Client)(nil)

func (c *Client) Name() string            { return "musicbrainz" }
func (c *Client) Kinds() []core.MediaKind { return []core.MediaKind{core.KindMusic} }

type artistCredit struct {
	Name   string `json:"name"`
	Artist struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"artist"`
}

type releaseGroup struct {
	ID               string         `json:"id"`
	Title            string         `json:"title"`
	FirstReleaseDate string         `json:"first-release-date"`
	PrimaryType      string         `json:"primary-type"`
	ArtistCredit     []artistCredit `json:"artist-credit"`
	Releases         []struct {
		ID     string `json:"id"`
		Status string `json:"status"`
	} `json:"releases"`
}

func (rg releaseGroup) entity() core.Entity {
	e := core.Entity{Kind: core.KindMusic, Title: rg.Title, IDs: map[string]string{"mbid": rg.ID}, Extra: map[string]string{}}
	if len(rg.FirstReleaseDate) >= 4 {
		e.Year, _ = strconv.Atoi(rg.FirstReleaseDate[:4])
	}
	var names []string
	for _, ac := range rg.ArtistCredit {
		names = append(names, ac.Name)
		if e.Extra["artist_mbid"] == "" {
			e.Extra["artist_mbid"] = ac.Artist.ID
		}
	}
	e.Extra["artist"] = strings.Join(names, ", ")
	if rg.PrimaryType != "" {
		e.Extra["type"] = rg.PrimaryType
	}
	e.ImageRefs = map[string]string{"poster": "https://coverartarchive.org/release-group/" + rg.ID + "/front-250"}
	return e
}

// Lookup searches release groups; "Artist - Album" searches both fields, "mbid:<id>" by id.
func (c *Client) Lookup(ctx context.Context, q core.Query) ([]core.Entity, error) {
	text := strings.TrimSpace(q.Text)
	if id, ok := strings.CutPrefix(text, "mbid:"); ok {
		e, err := c.Get(ctx, core.KindMusic, id)
		if err != nil {
			return nil, err
		}
		return []core.Entity{*e}, nil
	}
	query := text
	if artist, album, ok := strings.Cut(text, " - "); ok {
		query = `releasegroup:"` + album + `" AND artist:"` + artist + `"`
	}
	var res struct {
		ReleaseGroups []releaseGroup `json:"release-groups"`
	}
	u := c.BaseURL + "/release-group?fmt=json&limit=20&query=" + url.QueryEscape(query)
	if err := c.G.Get(ctx, u, 24*time.Hour, &res); err != nil {
		return nil, err
	}
	out := make([]core.Entity, 0, len(res.ReleaseGroups))
	for _, rg := range res.ReleaseGroups {
		out = append(out, rg.entity())
	}
	return out, nil
}

// Get returns one release group with its track count (from its first official release).
func (c *Client) Get(ctx context.Context, _ core.MediaKind, id string) (*core.Entity, error) {
	var rg releaseGroup
	if err := c.G.Get(ctx, c.BaseURL+"/release-group/"+url.PathEscape(id)+"?fmt=json&inc=artist-credits+releases", 7*24*time.Hour, &rg); err != nil {
		return nil, err
	}
	e := rg.entity()
	for _, r := range rg.Releases {
		if r.Status != "" && r.Status != "Official" {
			continue
		}
		var rel struct {
			Media []struct {
				TrackCount int `json:"track-count"`
			} `json:"media"`
		}
		if err := c.G.Get(ctx, c.BaseURL+"/release/"+url.PathEscape(r.ID)+"?fmt=json&inc=media", 7*24*time.Hour, &rel); err == nil {
			n := 0
			for _, m := range rel.Media {
				n += m.TrackCount
			}
			e.Extra["tracks"] = strconv.Itoa(n)
			e.Extra["discs"] = strconv.Itoa(len(rel.Media))
		}
		break
	}
	return &e, nil
}
