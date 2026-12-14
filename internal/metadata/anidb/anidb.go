// Package anidb resolves anime with AniDB: titles are searched in AniDB's daily titles dump
// (AniDB has no search call) and details come from its HTTP API.
package anidb

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/metadata"
)

// DefaultURL is the AniDB HTTP API.
const DefaultURL = "http://api.anidb.net:9001/httpapi"

// TitlesURL is AniDB's daily dump of every anime title (gzip XML).
const TitlesURL = "https://anidb.net/api/anime-titles.xml.gz"

// ImageBase prefixes AniDB pictures (references only).
const ImageBase = "https://cdn.anidb.net/images/main/"

// Info describes the provider for Settings → Providers.
var Info = metadata.Info{
	Name:      "anidb",
	Label:     "AniDB",
	Kinds:     []core.MediaKind{core.KindTV, core.KindMovie},
	Role:      metadata.RoleSearch,
	About:     "Finds anime by any of its titles (romaji, English, Japanese, synonyms) and gives AniDB's episode lists with specials, plus MyAnimeList, IMDb and TMDB ids.",
	SignupURL: "https://anidb.net/software/add",
	Terms:     "Needs a registered HTTP API client (name and version). Non-commercial use only. At most one call every 2 seconds and the titles dump at most once a day, both cached by arrgo; abusive clients are banned.",
	Fields: []metadata.Field{
		{Name: "client", Label: "Client name", Required: true, Help: "The lowercase client name registered in AniDB → Settings → Clients (HTTP API)."},
		{Name: "clientver", Label: "Client version", Required: true, Help: "The client version number registered with it (for example 1)."},
	},
}

// Client is the AniDB provider (anime).
type Client struct {
	BaseURL   string
	TitlesURL string
	G         *metadata.JSONGetter // HTTP API: not cached by the getter (errors come with HTTP 200)
	Dump      *metadata.JSONGetter // titles dump, cached for 24 h
	cache     metadata.Cache
	cred      metadata.Creds

	mu     sync.Mutex
	index  []title
	loaded time.Time
}

// New returns a client that waits 2 s between API calls and downloads the titles dump at most
// once a day.
func New(base string, cache metadata.Cache, cred metadata.Creds) *Client {
	if base == "" {
		base = DefaultURL
	}
	return &Client{BaseURL: base, TitlesURL: TitlesURL, cache: cache, cred: cred,
		G:    &metadata.JSONGetter{Name: Info.Name, Interval: 2 * time.Second},
		Dump: &metadata.JSONGetter{Name: Info.Name, Cache: cache}}
}

var (
	_ core.MetadataProvider = (*Client)(nil)
	_ core.IDKeyer          = (*Client)(nil)
)

func (c *Client) Name() string            { return Info.Name }
func (c *Client) Kinds() []core.MediaKind { return Info.Kinds }
func (c *Client) IDKey() string           { return Info.Name }

func (c *Client) creds() (client, ver string, ok bool) {
	if c.cred == nil {
		return "", "", false
	}
	client, ver = strings.ToLower(strings.TrimSpace(c.cred("client"))), strings.TrimSpace(c.cred("clientver"))
	return client, ver, client != "" && ver != ""
}

// gunzip returns b decompressed when it is gzip data (AniDB compresses every answer).
func gunzip(b []byte) ([]byte, error) {
	if len(b) < 2 || b[0] != 0x1f || b[1] != 0x8b {
		return b, nil
	}
	zr, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		return nil, fmt.Errorf("anidb: %w", err)
	}
	defer zr.Close()
	return io.ReadAll(io.LimitReader(zr, 256<<20))
}

// xmlTitle is a <title xml:lang=".." type=".."> of the dump and of the API.
type xmlTitle struct {
	Lang  string `xml:"http://www.w3.org/XML/1998/namespace lang,attr"`
	Type  string `xml:"type,attr"`
	Value string `xml:",chardata"`
}

// title is one anime of the dump index.
type title struct {
	aid      int
	main     string
	original string   // official Japanese title
	others   []string // every other title
	norm     []string // normalised titles, main first
}

func normalize(s string) string {
	var b strings.Builder
	space := false
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			if space && b.Len() > 0 {
				b.WriteByte(' ')
			}
			b.WriteRune(r)
			space = false
		} else {
			space = true
		}
	}
	return b.String()
}

func parseTitles(b []byte) ([]title, error) {
	var dump struct {
		Anime []struct {
			AID    int        `xml:"aid,attr"`
			Titles []xmlTitle `xml:"title"`
		} `xml:"anime"`
	}
	if err := xml.Unmarshal(b, &dump); err != nil {
		return nil, fmt.Errorf("anidb titles: %w", err)
	}
	out := make([]title, 0, len(dump.Anime))
	for _, a := range dump.Anime {
		t := title{aid: a.AID}
		for _, x := range a.Titles {
			v := strings.TrimSpace(x.Value)
			switch {
			case v == "":
				continue
			case x.Type == "main" && t.main == "":
				t.main = v
				t.norm = append([]string{normalize(v)}, t.norm...)
				continue
			case x.Type == "official" && x.Lang == "ja" && t.original == "":
				t.original = v
			}
			t.others = append(t.others, v)
			t.norm = append(t.norm, normalize(v))
		}
		if t.main != "" {
			out = append(out, t)
		}
	}
	return out, nil
}

// titles returns the parsed dump, downloading it again once a day.
func (c *Client) titles(ctx context.Context) ([]title, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.index != nil && time.Since(c.loaded) < 24*time.Hour {
		return c.index, nil
	}
	raw, err := c.Dump.GetRaw(ctx, c.TitlesURL, "", 24*time.Hour)
	if err != nil {
		return nil, err
	}
	b, err := gunzip(raw)
	if err != nil {
		return nil, err
	}
	idx, err := parseTitles(b)
	if err != nil {
		return nil, err
	}
	c.index, c.loaded = idx, time.Now()
	return idx, nil
}

// score rates how well a normalised query matches an anime's titles (0 = no match).
func (t title) score(q string, words []string) int {
	best := 0
	for i, n := range t.norm {
		s := 0
		switch {
		case n == q:
			s = 100
		case strings.HasPrefix(n, q):
			s = 60
		case strings.Contains(n, q):
			s = 40
		default:
			all := true
			for _, w := range words {
				if !strings.Contains(n, w) {
					all = false
					break
				}
			}
			if all {
				s = 20
			}
		}
		if s > 0 && i == 0 {
			s += 5 // the main title wins ties
		}
		best = max(best, s)
	}
	return best
}

// Lookup searches the titles dump. The dump has no type or year, so results carry the
// requested kind and no year; Get gives the details.
func (c *Client) Lookup(ctx context.Context, q core.Query) ([]core.Entity, error) {
	if _, _, ok := c.creds(); !ok {
		return nil, metadata.ErrNotConfigured
	}
	query := normalize(q.Text)
	if query == "" {
		return nil, nil
	}
	idx, err := c.titles(ctx)
	if err != nil {
		return nil, err
	}
	type hit struct {
		t     *title
		score int
	}
	var hits []hit
	words := strings.Fields(query)
	for i := range idx {
		if s := idx[i].score(query, words); s > 0 {
			hits = append(hits, hit{&idx[i], s})
		}
	}
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].score != hits[j].score {
			return hits[i].score > hits[j].score
		}
		return hits[i].t.aid < hits[j].t.aid
	})
	kind := q.Kind
	if kind == "" {
		kind = core.KindTV
	}
	out := make([]core.Entity, 0, min(len(hits), 20))
	for _, h := range hits[:min(len(hits), 20)] {
		e := core.Entity{Kind: kind, Title: h.t.main, IDs: map[string]string{Info.Name: strconv.Itoa(h.t.aid)}, Extra: map[string]string{}}
		if h.t.original != "" {
			e.Extra["original_title"] = h.t.original
		}
		if len(h.t.others) > 0 {
			e.Extra["alt_titles"] = strings.Join(h.t.others, "|")
		}
		out = append(out, e)
	}
	return out, nil
}

type xmlAnime struct {
	XMLName      xml.Name
	ID           int        `xml:"id,attr"`
	Type         string     `xml:"type"`
	EpisodeCount int        `xml:"episodecount"`
	StartDate    string     `xml:"startdate"`
	EndDate      string     `xml:"enddate"`
	Titles       []xmlTitle `xml:"titles>title"`
	Description  string     `xml:"description"`
	Picture      string     `xml:"picture"`
	Resources    []struct {
		Type     int `xml:"type,attr"`
		Entities []struct {
			Identifiers []string `xml:"identifier"`
		} `xml:"externalentity"`
	} `xml:"resources>resource"`
	Episodes []struct {
		EpNo struct {
			Type  int    `xml:"type,attr"`
			Value string `xml:",chardata"`
		} `xml:"epno"`
		Length  int        `xml:"length"`
		Airdate string     `xml:"airdate"`
		Titles  []xmlTitle `xml:"title"`
		Summary string     `xml:"summary"`
	} `xml:"episodes>episode"`
	// The root element is <error> when AniDB refuses the request.
	Error string `xml:",chardata"`
}

// AniDB resource types holding cross ids.
const (
	resMAL  = 2
	resIMDb = 43
	resTMDB = 44
)

var linkRE = regexp.MustCompile(`https?://anidb\.net/\S+ \[([^\]]+)\]`)

func clean(s string) string { return strings.TrimSpace(linkRE.ReplaceAllString(s, "$1")) }

func digits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func year(date string) int {
	if len(date) < 4 {
		return 0
	}
	y, _ := strconv.Atoi(date[:4])
	return y
}

func pickTitle(ts []xmlTitle) string {
	for _, lang := range []string{"en", "x-jat"} {
		for _, t := range ts {
			if t.Lang == lang && strings.TrimSpace(t.Value) != "" {
				return strings.TrimSpace(t.Value)
			}
		}
	}
	if len(ts) > 0 {
		return strings.TrimSpace(ts[0].Value)
	}
	return ""
}

// fetch returns the anime XML, from cache.db when possible. Error answers are never cached.
func (c *Client) fetch(ctx context.Context, id string) (*xmlAnime, error) {
	client, ver, ok := c.creds()
	if !ok {
		return nil, metadata.ErrNotConfigured
	}
	key := "anidb:anime:" + id
	var b []byte
	if c.cache != nil {
		b, _ = c.cache.Get(ctx, key)
	}
	fresh := b == nil
	if fresh {
		v := url.Values{"request": {"anime"}, "client": {client}, "clientver": {ver}, "protover": {"1"}, "aid": {id}}
		raw, err := c.G.GetRaw(ctx, c.BaseURL+"?"+v.Encode(), "application/xml", 0)
		if err != nil {
			return nil, err
		}
		if b, err = gunzip(raw); err != nil {
			return nil, err
		}
	}
	var a xmlAnime
	if err := xml.Unmarshal(b, &a); err != nil {
		return nil, fmt.Errorf("anidb: %w", err)
	}
	if a.XMLName.Local == "error" {
		msg := strings.TrimSpace(a.Error)
		low := strings.ToLower(msg)
		switch {
		case strings.Contains(low, "not found"):
			return nil, fmt.Errorf("anidb %s: %w", id, core.ErrNotFound)
		case strings.Contains(low, "banned"):
			return nil, &core.RetryAfterError{After: 6 * time.Hour, Err: errors.New("anidb: banned by AniDB (too many requests)")}
		}
		return nil, errors.New("anidb: " + msg)
	}
	if a.XMLName.Local != "anime" {
		return nil, fmt.Errorf("anidb: unexpected answer <%s>", a.XMLName.Local)
	}
	if fresh && c.cache != nil {
		_ = c.cache.Put(ctx, key, b, 7*24*time.Hour)
	}
	return &a, nil
}

// Get returns one anime; a series has its regular episodes in season 1 (with absolute
// numbers) and its specials in season 0.
func (c *Client) Get(ctx context.Context, _ core.MediaKind, id string) (*core.Entity, error) {
	if !digits(id) {
		return nil, fmt.Errorf("anidb: bad id %q: %w", id, core.ErrNotFound)
	}
	a, err := c.fetch(ctx, id)
	if err != nil {
		return nil, err
	}
	e := core.Entity{Kind: core.KindTV, Year: year(a.StartDate), Overview: clean(a.Description),
		IDs: map[string]string{Info.Name: strconv.Itoa(a.ID)}, Extra: map[string]string{}}
	if a.Type == "Movie" {
		e.Kind = core.KindMovie
	}
	var others []string
	for _, t := range a.Titles {
		v := strings.TrimSpace(t.Value)
		switch {
		case v == "":
		case t.Type == "main" && e.Title == "":
			e.Title = v
		default:
			if t.Type == "official" && t.Lang == "ja" && e.Extra["original_title"] == "" {
				e.Extra["original_title"] = v
			}
			others = append(others, v)
		}
	}
	if len(others) > 0 {
		e.Extra["alt_titles"] = strings.Join(others, "|")
	}
	for _, r := range a.Resources {
		for _, ent := range r.Entities {
			for _, idf := range ent.Identifiers {
				idf = strings.TrimSpace(idf)
				switch {
				case r.Type == resMAL && digits(idf):
					metadata.Fill(&e, map[string]string{"mal": idf}, nil, nil)
				case r.Type == resIMDb && strings.HasPrefix(idf, "tt"):
					metadata.Fill(&e, map[string]string{"imdb": idf}, nil, nil)
				case r.Type == resIMDb && digits(idf):
					metadata.Fill(&e, map[string]string{"imdb": "tt" + idf}, nil, nil)
				case r.Type == resTMDB && digits(idf):
					metadata.Fill(&e, map[string]string{"tmdb": idf}, nil, nil)
				}
			}
		}
	}
	if a.Picture != "" {
		e.ImageRefs = map[string]string{"poster": ImageBase + a.Picture}
	}
	if len(a.StartDate) == 10 {
		if e.Kind == core.KindMovie {
			e.Extra["release_date"] = a.StartDate
		} else {
			e.Extra["air_date"] = a.StartDate
		}
	}
	today := time.Now().Format("2006-01-02")
	switch {
	case a.StartDate != "" && a.StartDate > today:
		e.Extra["status"] = "Upcoming"
	case a.EndDate != "" && a.EndDate <= today:
		e.Extra["status"] = "Ended"
	case a.StartDate != "":
		e.Extra["status"] = "Continuing"
	}
	for _, ep := range a.Episodes {
		season, num := 1, 0
		switch ep.EpNo.Type {
		case 1: // regular
			num, _ = strconv.Atoi(strings.TrimSpace(ep.EpNo.Value))
		case 2: // special: "S1"
			season = 0
			num, _ = strconv.Atoi(strings.TrimPrefix(strings.TrimSpace(ep.EpNo.Value), "S"))
		}
		if num <= 0 {
			continue // credits, trailers, parodies, others
		}
		if season == 1 && ep.Length > 0 && e.Extra["runtime"] == "" {
			e.Extra["runtime"] = strconv.Itoa(ep.Length)
		}
		if e.Kind == core.KindMovie {
			continue
		}
		child := core.Entity{Kind: core.KindTV, Season: season, Episode: num, Title: pickTitle(ep.Titles),
			Overview: clean(ep.Summary), Year: year(ep.Airdate), Extra: map[string]string{}}
		if ep.Airdate != "" {
			child.Extra["air_date"] = ep.Airdate
		}
		if season == 1 {
			child.Extra["absolute"] = strconv.Itoa(num)
		}
		e.Children = append(e.Children, child)
	}
	sort.SliceStable(e.Children, func(i, j int) bool {
		ci, cj := e.Children[i], e.Children[j]
		if ci.Season != cj.Season {
			return ci.Season > cj.Season // regular episodes first, specials after
		}
		return ci.Episode < cj.Episode
	})
	return &e, nil
}
