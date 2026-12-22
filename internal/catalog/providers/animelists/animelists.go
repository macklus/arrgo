// Package animelists fills in the missing ids of anime (AniDB, MyAnimeList, AniList, TheTVDB,
// TMDB, IMDb) from the community anime-lists mapping.
//
// It uses Fribb/anime-lists' anime-list-full.json rather than Anime-Lists/anime-lists' XML:
// the JSON is built from that XML plus anime-offline-database, so it carries the same
// AniDB↔TVDB/TMDB/IMDb links and also the MyAnimeList and AniList ids that arrgo's anime
// providers use.
package animelists

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"sync"
	"time"

	"github.com/macklus/arrgo/internal/catalog"
	"github.com/macklus/arrgo/internal/core"
)

// DefaultURL is the Fribb/anime-lists mapping file.
const DefaultURL = "https://raw.githubusercontent.com/Fribb/anime-lists/master/anime-list-full.json"

// Info describes the enricher for Settings → Metadata providers.
var Info = catalog.Info{
	Name:  "animelists",
	Label: "Anime-Lists",
	Kinds: []core.MediaKind{core.KindTV, core.KindMovie},
	Role:  catalog.RoleEnrich,
	About: "Links anime between AniDB, MyAnimeList, AniList, TheTVDB, TMDB and IMDb, so an anime found on one site gets the ids of the others.",
	Terms: "Free community mapping (Fribb/anime-lists on GitHub, no licence stated), downloaded at most once a day (about 8 MB).",
}

// Client is the anime-lists enricher.
type Client struct {
	URL string
	G   *catalog.JSONGetter

	mu     sync.Mutex
	idx    *index
	loaded time.Time
}

// New returns the enricher. The mapping is public, so cred is unused.
func New(base string, cache catalog.Cache, _ catalog.Creds) *Client {
	if base == "" {
		base = DefaultURL
	}
	return &Client{URL: base, G: &catalog.JSONGetter{Name: Info.Name, Cache: cache}}
}

var _ core.Enricher = (*Client)(nil)

func (c *Client) Name() string            { return Info.Name }
func (c *Client) Kinds() []core.MediaKind { return Info.Kinds }

type entry struct {
	Type      string   `json:"type"`
	AniDB     int64    `json:"anidb_id"`
	AniList   int64    `json:"anilist_id"`
	MAL       int64    `json:"mal_id"`
	TVDB      int64    `json:"tvdb_id"`
	IMDb      []string `json:"imdb_id"`
	TheMovieD struct {
		TV    int64   `json:"tv"`
		Movie []int64 `json:"movie"`
	} `json:"themoviedb_id"`
	Season struct {
		TVDB *int `json:"tvdb"`
		TMDB *int `json:"tmdb"`
	} `json:"season"`
	Offset *struct {
		TVDB int `json:"tvdb"`
		TMDB int `json:"tmdb"`
	} `json:"episode_offset"`
}

// index finds entries by id. AniDB, MyAnimeList and AniList ids name one entry; TheTVDB, TMDB
// and IMDb ids are shared by every season (each one an AniDB entry) of a series.
type index struct {
	entries []entry
	by      map[string][]int // "<key>:<id>" → entries
}

func key(k string, id int64) string { return k + ":" + strconv.FormatInt(id, 10) }

func parse(b []byte) (*index, error) {
	var es []entry
	if err := json.Unmarshal(b, &es); err != nil {
		return nil, fmt.Errorf("animelists: %w", err)
	}
	ix := &index{entries: es, by: map[string][]int{}}
	add := func(k string, i int) { ix.by[k] = append(ix.by[k], i) }
	for i, e := range es {
		if e.AniDB > 0 {
			add(key("anidb", e.AniDB), i)
		}
		if e.MAL > 0 {
			add(key("mal", e.MAL), i)
		}
		if e.AniList > 0 {
			add(key("anilist", e.AniList), i)
		}
		if e.TVDB > 0 {
			add(key("tvdb", e.TVDB), i)
		}
		if e.TheMovieD.TV > 0 {
			add(key("tmdbtv", e.TheMovieD.TV), i)
		}
		for _, m := range e.TheMovieD.Movie {
			add(key("tmdbmovie", m), i)
		}
		for _, im := range e.IMDb {
			if im != "" {
				add("imdb:"+im, i)
			}
		}
	}
	return ix, nil
}

func (c *Client) load(ctx context.Context) (*index, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.idx != nil && time.Since(c.loaded) < 24*time.Hour {
		return c.idx, nil
	}
	b, err := c.G.GetRaw(ctx, c.URL, "application/json", 24*time.Hour)
	if err != nil {
		return nil, err
	}
	ix, err := parse(b)
	if err != nil {
		return nil, err
	}
	c.idx, c.loaded = ix, time.Now()
	return ix, nil
}

// first is a series' first season without an episode offset: the entry a series id stands for.
func (e entry) first() bool {
	s := e.Season.TVDB
	if s == nil {
		s = e.Season.TMDB
	}
	return (s == nil || *s == 1) && e.Offset == nil
}

// find picks the entry the entity stands for, or -1 when its ids are unknown or ambiguous.
func (ix *index) find(e *core.Entity) int {
	for _, k := range []string{"anidb", "mal", "anilist"} {
		if id, err := strconv.ParseInt(e.IDs[k], 10, 64); err == nil {
			if hits := ix.by[key(k, id)]; len(hits) > 0 {
				return hits[0]
			}
		}
	}
	var shared []string
	if id, err := strconv.ParseInt(e.IDs["tmdb"], 10, 64); err == nil {
		if e.Kind == core.KindMovie {
			shared = append(shared, key("tmdbmovie", id))
		} else {
			shared = append(shared, key("tmdbtv", id))
		}
	}
	if id, err := strconv.ParseInt(e.IDs["tvdb"], 10, 64); err == nil && e.Kind == core.KindTV {
		shared = append(shared, key("tvdb", id))
	}
	if im := e.IDs["imdb"]; im != "" {
		shared = append(shared, "imdb:"+im)
	}
	for _, k := range shared {
		hits := ix.by[k]
		if len(hits) == 1 {
			return hits[0]
		}
		pick := -1
		for _, h := range hits {
			if ix.entries[h].first() {
				if pick >= 0 {
					pick = -2 // more than one first season: ambiguous
					break
				}
				pick = h
			}
		}
		if pick >= 0 {
			return pick
		}
	}
	return -1
}

// Enrich fills the anime ids the entity lacks. It does nothing when the entity has none of
// the mapped ids or the mapping does not know them.
func (c *Client) Enrich(ctx context.Context, e *core.Entity) error {
	has := false
	for _, k := range []string{"anidb", "mal", "anilist", "tvdb", "tmdb", "imdb"} {
		if e.IDs[k] != "" {
			has = true
		}
	}
	if !has {
		return nil
	}
	ix, err := c.load(ctx)
	if err != nil {
		return err
	}
	i := ix.find(e)
	if i < 0 {
		return nil
	}
	m := ix.entries[i]
	ids := map[string]string{}
	set := func(k string, v int64) {
		if v > 0 {
			ids[k] = strconv.FormatInt(v, 10)
		}
	}
	set("anidb", m.AniDB)
	set("mal", m.MAL)
	set("anilist", m.AniList)
	if e.Kind == core.KindMovie {
		if len(m.TheMovieD.Movie) > 0 {
			set("tmdb", m.TheMovieD.Movie[0])
		}
	} else {
		set("tvdb", m.TVDB)
		set("tmdb", m.TheMovieD.TV)
	}
	if len(m.IMDb) > 0 {
		ids["imdb"] = m.IMDb[0]
	}
	catalog.Fill(e, ids, nil, nil)
	return nil
}
