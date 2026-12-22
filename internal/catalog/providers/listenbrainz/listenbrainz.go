// Package listenbrainz enriches albums with their popularity on ListenBrainz: how many
// listens and listeners a MusicBrainz release group has.
package listenbrainz

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/macklus/arrgo/internal/catalog"
	"github.com/macklus/arrgo/internal/core"
)

// DefaultURL is the ListenBrainz API.
const DefaultURL = "https://api.listenbrainz.org"

// Info describes the provider in Settings → Metadata providers.
var Info = catalog.Info{
	Name:  "listenbrainz",
	Label: "ListenBrainz",
	Kinds: []core.MediaKind{core.KindMusic},
	Role:  catalog.RoleEnrich,
	About: "Adds how popular an album is on ListenBrainz (total listens and listeners), for albums with a MusicBrainz id.",
	Terms: "No key needed. Rate limited per IP (see the X-RateLimit headers); data is open (CC0) from the MetaBrainz Foundation.",
}

// Client is the ListenBrainz enricher (albums).
type Client struct {
	BaseURL string
	G       *catalog.JSONGetter
}

// New returns an enricher making at most one call per second. cred is unused: the
// popularity endpoints need no token.
func New(base string, cache catalog.Cache, _ catalog.Creds) *Client {
	if base == "" {
		base = DefaultURL
	}
	return &Client{BaseURL: strings.TrimRight(base, "/"), G: &catalog.JSONGetter{Name: Info.Name, Cache: cache, Interval: time.Second}}
}

var _ core.Enricher = (*Client)(nil)

func (c *Client) Name() string            { return Info.Name }
func (c *Client) Kinds() []core.MediaKind { return Info.Kinds }

type popularity struct {
	MBID      string `json:"release_group_mbid"`
	Listens   *int64 `json:"total_listen_count"`
	Listeners *int64 `json:"total_user_count"`
}

func count(n *int64) string {
	if n == nil || *n <= 0 {
		return ""
	}
	return strconv.FormatInt(*n, 10)
}

// Enrich fills Extra "popularity" (total listens) and "listeners" (distinct users) of the
// release group in IDs["mbid"]; entities without an mbid are skipped.
func (c *Client) Enrich(ctx context.Context, e *core.Entity) error {
	mbid := e.IDs["mbid"]
	if mbid == "" {
		return nil
	}
	var res []popularity
	body := map[string][]string{"release_group_mbids": {mbid}}
	if err := c.G.Post(ctx, c.BaseURL+"/1/popularity/release-group", body, 7*24*time.Hour, &res); err != nil {
		if errors.Is(err, core.ErrNotFound) {
			return nil
		}
		return err
	}
	for _, p := range res {
		if p.MBID == "" || strings.EqualFold(p.MBID, mbid) {
			catalog.Fill(e, nil, nil, map[string]string{"popularity": count(p.Listens), "listeners": count(p.Listeners)})
			break
		}
	}
	return nil
}
