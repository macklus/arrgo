// Package wikidata fills the cross ids of an entity (IMDb, TMDB, TVDB, MusicBrainz, Open
// Library, AniList, Steam...) from any id it already has, with one Wikidata SPARQL query, and
// finds video games on every platform (games.go).
package wikidata

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/macklus/arrgo/internal/catalog"
	"github.com/macklus/arrgo/internal/core"
)

// DefaultURL is the Wikidata Query Service SPARQL endpoint.
const DefaultURL = "https://query.wikidata.org/sparql"

// Info describes the provider for Settings → Metadata providers.
var Info = catalog.Info{
	Name:  "wikidata",
	Label: "Wikidata",
	Kinds: []core.MediaKind{core.KindMovie, core.KindTV, core.KindMusic, core.KindBook, core.KindGame},
	Role:  catalog.RoleEnrich,
	About: "Links the ids other services use for the same title (IMDb, TMDB, TVDB, MusicBrainz, Open Library, ISBN, AniList, MyAnimeList, AniDB, Discogs, TVmaze, Steam, IGDB), so every provider can find it.",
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
	core.KindGame:  {{P: "P1733", Key: "steam"}, {P: "P5794", Key: "igdb"}},
}

// gameExtra are the game properties read into Extra when empty: platforms (as arrgo slugs)
// and the labels of developers, publishers and genres.
var gameExtra = map[string]string{"P400": "platforms", "P178": "developer", "P123": "publisher", "P136": "genres"}

// lookupKeys are the ids a query can be keyed on, strongest first.
// ISBN is not one: Wikidata stores it hyphenated on editions, and matching it without
// hyphens scans every ISBN (close to the 60 s query limit).
var lookupKeys = []string{"imdb", "tmdb", "tvdb", "mbid", "olid", "steam"}

// artistProp is the MusicBrainz artist id, read through the album's performer (P175).
const artistProp = "P434"

// Client is the Wikidata enricher.
type Client struct {
	BaseURL string
	G       *catalog.JSONGetter
}

// New returns a Wikidata client sending at most one query per second. cred is unused: the
// service needs no key.
func New(base string, cache catalog.Cache, _ catalog.Creds) *Client {
	if base == "" {
		base = DefaultURL
	}
	return &Client{BaseURL: base, G: &catalog.JSONGetter{Name: Info.Name, Cache: cache, Interval: time.Second}}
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
	if id := e.IDs["wikidata"]; e.Kind == core.KindGame && qidRE.MatchString(id) {
		match = "VALUES ?item { wd:" + id + " }"
	}
	for _, k := range lookupKeys {
		if match != "" {
			break
		}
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
	if e.Kind == core.KindGame {
		values = append(values, "wdt:P400")
	}
	// The optimizer hint keeps the written order: without it the query service may evaluate
	// the property branches before ?item is bound, scanning every value (a 60 s timeout).
	q := "SELECT ?item ?prop ?v ?x WHERE {\n  hint:Query hint:optimizer \"None\" .\n  { SELECT ?item WHERE { " + match + " } LIMIT 1 }\n" +
		"  { VALUES ?prop { " + strings.Join(values, " ") + " } ?item ?prop ?v . }\n"
	if e.Kind == core.KindMusic {
		q += "  UNION { ?item wdt:P175/wdt:" + artistProp + " ?v . BIND(wdt:" + artistProp + " AS ?prop) }\n"
	}
	if e.Kind == core.KindGame {
		q += "  UNION { VALUES ?prop { wdt:P178 wdt:P123 wdt:P136 } ?item ?prop ?x .\n" +
			"    ?x rdfs:label ?v . FILTER(LANG(?v) = \"en\" || LANG(?v) = \"mul\") }\n"
	}
	return q + "}"
}

type result struct {
	Results struct {
		Bindings []struct {
			Item struct {
				Value string `json:"value"`
			} `json:"item"`
			Prop struct {
				Value string `json:"value"`
			} `json:"prop"`
			V struct {
				Value string `json:"value"`
				Lang  string `json:"xml:lang"`
			} `json:"v"`
			X struct {
				Value string `json:"value"`
			} `json:"x"`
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
	gameVals := map[string][]string{} // key → platform slugs or label items (?x), in order
	labels := map[string]string{}     // label item → its label, English over "mul"
	for _, row := range res.Results.Bindings {
		pid := lastSegment(row.Prop.Value)
		v := strings.TrimSpace(row.V.Value)
		if e.Kind == core.KindGame {
			if qid := lastSegment(row.Item.Value); ids["wikidata"] == "" && qidRE.MatchString(qid) {
				ids["wikidata"] = qid
			}
			if key, ok := gameExtra[pid]; ok {
				if key == "platforms" {
					v = platformQIDs[lastSegment(v)]
				} else if x := row.X.Value; x != "" && v != "" {
					if labels[x] == "" || row.V.Lang == "en" {
						labels[x] = v
					}
					v = x
				} else {
					v = ""
				}
				if v != "" {
					gameVals[key] = addUnique(gameVals[key], v)
				}
				continue
			}
		}
		p, ok := byProp[pid]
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
	for key, vs := range gameVals {
		sep := ", "
		if key == "platforms" {
			sep = ","
		} else {
			for i, x := range vs {
				vs[i] = labels[x]
			}
		}
		extra[key] = strings.Join(vs, sep)
	}
	catalog.Fill(e, ids, nil, extra)
	return nil
}
