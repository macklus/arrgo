// Package wikidata fills the cross ids of an entity (IMDb, TMDB, TVDB, MusicBrainz, Open
// Library, AniList...) from any id it already has, with one Wikidata SPARQL query.
package wikidata

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/metadata"
)

// DefaultURL is the Wikidata Query Service SPARQL endpoint.
const DefaultURL = "https://query.wikidata.org/sparql"

// Info describes the provider for Settings → Providers.
var Info = metadata.Info{
	Name:  "wikidata",
	Label: "Wikidata",
	Kinds: []core.MediaKind{core.KindMovie, core.KindTV, core.KindMusic, core.KindBook},
	Role:  metadata.RoleEnrich,
	About: "Links the ids other services use for the same title (IMDb, TMDB, TVDB, MusicBrainz, Open Library, ISBN, AniList, MyAnimeList, AniDB, Discogs, TVmaze), so every provider can find it.",
	Terms: "No key needed. Data is CC0. The public query service limits each client to 60 s of query time per minute and 5 parallel queries; arrgo sends at most one query per second.",
}

// prop is a Wikidata property and where its value goes.
type prop struct {
	P     string
	Key   string // Entity.IDs key, or Extra key when Extra is true
	Extra bool
}

// props lists, per kind, the properties filled; the first ones that the entity has are the
// lookup keys, in this order.
var props = map[core.MediaKind][]prop{
	core.KindMovie: {{P: "P345", Key: "imdb"}, {P: "P4947", Key: "tmdb"}, {P: "P8729", Key: "anilist"}, {P: "P4086", Key: "mal"}, {P: "P5646", Key: "anidb"}},
	core.KindTV: {{P: "P345", Key: "imdb"}, {P: "P4983", Key: "tmdb"}, {P: "P4835", Key: "tvdb"}, {P: "P8600", Key: "tvmaze"},
		{P: "P8729", Key: "anilist"}, {P: "P4086", Key: "mal"}, {P: "P5646", Key: "anidb"}},
	core.KindMusic: {{P: "P436", Key: "mbid"}, {P: "P1954", Key: "discogs"}},
	core.KindBook:  {{P: "P648", Key: "olid"}, {P: "P212", Key: "isbn"}},
}

// lookupKeys are the ids a query can be keyed on, strongest first.
// ISBN is not one: Wikidata stores it hyphenated on editions, and matching it without
// hyphens scans every ISBN (close to the 60 s query limit).
var lookupKeys = []string{"imdb", "tmdb", "tvdb", "mbid", "olid"}

// artistProp is the MusicBrainz artist id, read through the album's performer (P175).
const artistProp = "P434"

// Client is the Wikidata enricher.
type Client struct {
	BaseURL string
	G       *metadata.JSONGetter
}

// New returns a Wikidata client sending at most one query per second. cred is unused: the
// service needs no key.
func New(base string, cache metadata.Cache, _ metadata.Creds) *Client {
	if base == "" {
		base = DefaultURL
	}
	return &Client{BaseURL: base, G: &metadata.JSONGetter{Name: Info.Name, Cache: cache, Interval: time.Second}}
}

var _ core.Enricher = (*Client)(nil)

func (c *Client) Name() string { return Info.Name }

func (c *Client) Kinds() []core.MediaKind { return Info.Kinds }

// safe reports whether an id can go inside a SPARQL string literal as is.
func safe(id string) bool {
	if id == "" || len(id) > 40 {
		return false
	}
	for _, r := range id {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r == '-') {
			return false
		}
	}
	return true
}

// query builds the SPARQL query, or "" when the entity has no usable id.
func query(e *core.Entity) string {
	ps := props[e.Kind]
	match := ""
	for _, k := range lookupKeys {
		id := e.IDs[k]
		if !safe(id) {
			continue
		}
		for _, p := range ps {
			if p.Key != k {
				continue
			}
			match = fmt.Sprintf(`?item wdt:%s "%s" .`, p.P, id)
			break
		}
		if match != "" {
			break
		}
	}
	if match == "" {
		return ""
	}
	values := make([]string, 0, len(ps))
	for _, p := range ps {
		values = append(values, "wdt:"+p.P)
	}
	q := "SELECT ?prop ?v WHERE {\n  { SELECT ?item WHERE { " + match + " } LIMIT 1 }\n" +
		"  { VALUES ?prop { " + strings.Join(values, " ") + " } ?item ?prop ?v . }\n"
	if e.Kind == core.KindMusic {
		q += "  UNION { ?item wdt:P175/wdt:" + artistProp + " ?v . BIND(wdt:" + artistProp + " AS ?prop) }\n"
	}
	return q + "}"
}

type result struct {
	Results struct {
		Bindings []struct {
			Prop struct {
				Value string `json:"value"`
			} `json:"prop"`
			V struct {
				Value string `json:"value"`
			} `json:"v"`
		} `json:"bindings"`
	} `json:"results"`
}

// Enrich fills the missing cross ids of the entity from the strongest id it has.
func (c *Client) Enrich(ctx context.Context, e *core.Entity) error {
	q := query(e)
	if q == "" {
		return nil
	}
	u := c.BaseURL + "?format=json&query=" + url.QueryEscape(q)
	b, err := c.G.GetRaw(ctx, u, "application/sparql-results+json", 7*24*time.Hour)
	if err != nil {
		if errors.Is(err, core.ErrNotFound) {
			return nil
		}
		return err
	}
	var res result
	if err := json.Unmarshal(b, &res); err != nil {
		return fmt.Errorf("wikidata: %w", err)
	}
	byProp := map[string]prop{artistProp: {P: artistProp, Key: "artist_mbid", Extra: true}}
	for _, p := range props[e.Kind] {
		byProp[p.P] = p
	}
	ids, extra := map[string]string{}, map[string]string{}
	for _, row := range res.Results.Bindings {
		p, ok := byProp[row.Prop.Value[strings.LastIndex(row.Prop.Value, "/")+1:]]
		v := strings.TrimSpace(row.V.Value)
		if !ok || v == "" {
			continue
		}
		switch p.Key {
		case "isbn":
			v = strings.ReplaceAll(v, "-", "")
		case "olid":
			if !strings.HasSuffix(v, "W") { // arrgo keys books on Open Library works
				continue
			}
		}
		dst := ids
		if p.Extra {
			dst = extra
		}
		if dst[p.Key] == "" {
			dst[p.Key] = v
		}
	}
	metadata.Fill(e, ids, nil, extra)
	return nil
}
