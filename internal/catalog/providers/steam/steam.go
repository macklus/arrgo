// Package steam finds PC games with the keyless Steam store endpoints: the store search
// (restricted to the Games category, so DLC, soundtracks, demos and videos stay out) and
// appdetails for the full record.
//
// There is no keyless full app list any more: ISteamApps/GetAppList answers 404 ("Method not
// found") and IStoreService/GetAppList needs a Web API key, so this provider has no local copy.
package steam

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/macklus/arrgo/internal/kit/fetch"

	"github.com/macklus/arrgo/internal/catalog"
	"github.com/macklus/arrgo/internal/core"
)

// DefaultURL is the Steam store (search and appdetails).
const DefaultURL = "https://store.steampowered.com"

// DefaultCDN serves the store artwork. The unhashed library capsule paths answer here for
// apps whose art predates hashed asset folders; newer apps only have header_image.
const DefaultCDN = "https://shared.akamai.steamstatic.com"

// Info describes the provider for Settings → Metadata providers.
var Info = catalog.Info{
	Name:  "steam",
	Label: "Steam",
	Kinds: []core.MediaKind{core.KindGame},
	Role:  catalog.RoleSearch,
	About: "Finds PC, Mac and Linux games in the Steam store without an API key, with release date, genres, developer, publisher, platforms and store artwork.",
	Terms: "Free, no key. Uses the public store endpoints, which Valve does not document: details are limited to about 200 calls every 5 minutes per IP. " +
		"Steam data and artwork belong to Valve and the game publishers: for personal use, and do not imply Valve endorses arrgo.",
}

const (
	searchTTL  = 24 * time.Hour
	detailsTTL = 7 * 24 * time.Hour
	// yearChecks is how many search results get their details fetched to apply a year filter.
	yearChecks = 5
)

// Client is the Steam provider (games).
type Client struct {
	BaseURL string // store: search and appdetails
	CDNURL  string // artwork, probed for the library capsule
	G       *catalog.JSONGetter
	Cache   catalog.Cache // remembers which artwork exists ("" = not cached)
	HTTP    *http.Client  // artwork probes
}

// New returns a client paced for appdetails' limit (about 200 calls / 5 min). Steam needs no
// credentials, so cred is unused.
func New(base string, cache catalog.Cache, _ catalog.Creds) *Client {
	if base == "" {
		base = DefaultURL
	}
	return &Client{BaseURL: strings.TrimRight(base, "/"), CDNURL: DefaultCDN, Cache: cache,
		HTTP: &http.Client{Timeout: 10 * time.Second},
		G:    &catalog.JSONGetter{Name: Info.Name, Cache: cache, Interval: 1500 * time.Millisecond}}
}

var (
	_ core.MetadataProvider = (*Client)(nil)
	_ core.IDKeyer          = (*Client)(nil)
)

func (c *Client) Name() string            { return Info.Name }
func (c *Client) Kinds() []core.MediaKind { return Info.Kinds }
func (c *Client) IDKey() string           { return Info.Name }

// pcPlatform reports whether a platform filter can match a Steam game ("" = any).
func pcPlatform(slug string) bool {
	switch slug {
	case "", "pc", "mac", "linux":
		return true
	}
	return false
}

type searchResult struct {
	Items []struct {
		Name string `json:"name"`
		Logo string `json:"logo"`
	} `json:"items"`
}

// appRE takes the app id out of a store asset URL (".../steam/apps/<id>/...").
var appRE = regexp.MustCompile(`/steam/apps/(\d+)/`)

// Lookup searches games by name in the store's Games category. A bare number or "steam:<id>"
// fetches that app.
func (c *Client) Lookup(ctx context.Context, q core.Query) ([]core.Entity, error) {
	if q.Kind != "" && q.Kind != core.KindGame {
		return nil, nil
	}
	if !pcPlatform(q.Platform) {
		return nil, nil
	}
	text := strings.TrimSpace(q.Text)
	if id, ok := strings.CutPrefix(text, Info.Name+":"); ok {
		e, err := c.Get(ctx, core.KindGame, id)
		if err != nil {
			return nil, err
		}
		return []core.Entity{*e}, nil
	}
	if text == "" {
		return nil, nil
	}
	v := url.Values{"term": {text}, "category1": {"998"}, "json": {"1"}, "count": {"25"},
		"l": {"english"}, "cc": {"US"}}
	var res searchResult
	if err := c.G.Get(ctx, c.BaseURL+"/search/results/?"+v.Encode(), searchTTL, &res); err != nil {
		return nil, err
	}
	var out []core.Entity
	seen := map[string]bool{}
	for _, it := range res.Items {
		m := appRE.FindStringSubmatch(it.Logo)
		if m == nil || seen[m[1]] { // bundles and packages have no app id
			continue
		}
		seen[m[1]] = true
		e := core.Entity{Kind: core.KindGame, Title: html.UnescapeString(it.Name),
			IDs: map[string]string{Info.Name: m[1]}, Extra: map[string]string{"platform": "pc"}}
		if it.Logo != "" {
			// The search logo is 120 px wide; the 231x87 capsule sits in the same folder.
			e.ImageRefs = map[string]string{"poster": strings.Replace(it.Logo, "capsule_sm_120.", "capsule_231x87.", 1)}
		}
		out = append(out, e)
	}
	if q.Year > 0 {
		out = c.byYear(ctx, out, q.Year)
	}
	return out, nil
}

// byYear keeps the results whose release year is within one of year. Only the first few are
// checked (appdetails is rate limited); a result whose year is unknown is kept.
func (c *Client) byYear(ctx context.Context, in []core.Entity, year int) []core.Entity {
	var out []core.Entity
	for i, e := range in {
		if i >= yearChecks {
			break
		}
		d, err := c.Get(ctx, core.KindGame, e.IDs[Info.Name])
		if err != nil {
			if ctx.Err() != nil {
				break
			}
			out = append(out, e)
			continue
		}
		if d.Year > 0 && (d.Year < year-1 || d.Year > year+1) {
			continue
		}
		if d.Extra["type"] != "" && d.Extra["type"] != "game" {
			continue
		}
		out = append(out, *d)
	}
	return out
}

type details struct {
	Type             string `json:"type"`
	Name             string `json:"name"`
	AppID            int64  `json:"steam_appid"`
	ShortDescription string `json:"short_description"`
	HeaderImage      string `json:"header_image"`
	Background       string `json:"background"`
	BackgroundRaw    string `json:"background_raw"`
	ReleaseDate      struct {
		ComingSoon bool   `json:"coming_soon"`
		Date       string `json:"date"`
	} `json:"release_date"`
	Platforms struct {
		Windows bool `json:"windows"`
		Mac     bool `json:"mac"`
		Linux   bool `json:"linux"`
	} `json:"platforms"`
	Genres []struct {
		Description string `json:"description"`
	} `json:"genres"`
	Developers []string `json:"developers"`
	Publishers []string `json:"publishers"`
}

type appAnswer struct {
	Success bool            `json:"success"`
	Data    json.RawMessage `json:"data"`
}

// Get returns a Steam app by its id.
func (c *Client) Get(ctx context.Context, kind core.MediaKind, providerID string) (*core.Entity, error) {
	if kind != "" && kind != core.KindGame {
		return nil, core.ErrNotFound
	}
	id := strings.TrimPrefix(strings.TrimSpace(providerID), Info.Name+":")
	if _, err := strconv.ParseInt(id, 10, 64); err != nil {
		return nil, core.ErrNotFound
	}
	v := url.Values{"appids": {id}, "l": {"english"}, "cc": {"US"}}
	var res map[string]appAnswer
	if err := c.G.Get(ctx, c.BaseURL+"/api/appdetails?"+v.Encode(), detailsTTL, &res); err != nil {
		return nil, err
	}
	a, ok := res[id]
	if !ok || !a.Success || len(a.Data) == 0 {
		return nil, fmt.Errorf("steam app %s: %w", id, core.ErrNotFound)
	}
	var d details
	if err := json.Unmarshal(a.Data, &d); err != nil {
		return nil, fmt.Errorf("steam: %w", err)
	}
	e := d.entity(id)
	if c.exists(ctx, c.asset(id, "library_600x900.jpg")) {
		e.ImageRefs["poster"] = c.asset(id, "library_600x900.jpg")
	}
	if e.ImageRefs["fanart"] == "" && c.exists(ctx, c.asset(id, "library_hero.jpg")) {
		e.ImageRefs["fanart"] = c.asset(id, "library_hero.jpg")
	}
	if len(e.ImageRefs) == 0 {
		e.ImageRefs = nil
	}
	return &e, nil
}

func (c *Client) asset(id, file string) string {
	return strings.TrimRight(c.CDNURL, "/") + "/store_item_assets/steam/apps/" + id + "/" + file
}

// exists probes an artwork URL with HEAD and remembers the answer for a week.
func (c *Client) exists(ctx context.Context, u string) bool {
	if c.CDNURL == "" {
		return false
	}
	key := Info.Name + ":head:" + u
	if c.Cache != nil {
		if b, ok := c.Cache.Get(ctx, key); ok {
			return string(b) == "1"
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, u, nil)
	if err != nil {
		return false
	}
	req.Header.Set("User-Agent", catalog.UserAgent)
	hc := c.HTTP
	if hc == nil {
		hc = http.DefaultClient
	}
	resp, err := hc.Do(req)
	err = fetch.RedactErr(err)
	if err != nil {
		return false // network trouble: not remembered
	}
	resp.Body.Close()
	ok := resp.StatusCode == http.StatusOK
	if c.Cache != nil && (ok || resp.StatusCode == http.StatusNotFound) {
		v := "0"
		if ok {
			v = "1"
		}
		_ = c.Cache.Put(ctx, key, []byte(v), detailsTTL)
	}
	return ok
}

var (
	breakRE = regexp.MustCompile(`(?i)<(br|/p|/li|/h\d)\s*/?>`)
	tagRE   = regexp.MustCompile(`<[^>]*>`)
	spaceRE = regexp.MustCompile(`\s+`)
)

// plain turns the store's HTML descriptions into text.
func plain(s string) string {
	s = tagRE.ReplaceAllString(breakRE.ReplaceAllString(s, " "), "")
	return strings.TrimSpace(spaceRE.ReplaceAllString(html.UnescapeString(s), " "))
}

func (d details) entity(id string) core.Entity {
	e := core.Entity{Kind: core.KindGame, Title: strings.TrimSpace(d.Name), Overview: plain(d.ShortDescription),
		IDs: map[string]string{Info.Name: id}, ImageRefs: map[string]string{},
		Extra: map[string]string{"platform": "pc"}}
	date, year := parseDate(d.ReleaseDate.Date)
	e.Year = year
	if date != "" {
		e.Extra["release_date"] = date
	}
	if d.HeaderImage != "" {
		e.ImageRefs["poster"] = d.HeaderImage
	}
	if bg := firstOf(d.BackgroundRaw, d.Background); bg != "" {
		e.ImageRefs["fanart"] = bg
	}
	var plats []string
	if d.Platforms.Windows {
		plats = append(plats, "pc")
	}
	if d.Platforms.Mac {
		plats = append(plats, "mac")
	}
	if d.Platforms.Linux {
		plats = append(plats, "linux")
	}
	if len(plats) > 0 {
		e.Extra["platforms"] = strings.Join(plats, ",")
	}
	var genres []string
	for _, g := range d.Genres {
		if s := strings.TrimSpace(g.Description); s != "" {
			genres = append(genres, s)
		}
	}
	if len(genres) > 0 {
		e.Extra["genres"] = strings.Join(genres, ", ")
	}
	if s := joinNames(d.Developers); s != "" {
		e.Extra["developer"] = s
	}
	if s := joinNames(d.Publishers); s != "" {
		e.Extra["publisher"] = s
	}
	if d.Type != "" {
		e.Extra["type"] = d.Type
	}
	return e
}

func firstOf(s ...string) string {
	for _, v := range s {
		if v != "" {
			return v
		}
	}
	return ""
}

func joinNames(in []string) string {
	var out []string
	for _, s := range in {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return strings.Join(out, ", ")
}

var yearRE = regexp.MustCompile(`\b(19[5-9]\d|2\d{3})\b`)

// parseDate reads the store's release dates ("18 Apr, 2011", "Apr 18, 2011", "Apr 2011",
// "Q1 2025", "2011", "Coming soon"). It returns YYYY-MM-DD when the day is known and the year
// whenever one is present.
func parseDate(s string) (date string, year int) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", 0
	}
	for _, layout := range []string{"2 Jan, 2006", "Jan 2, 2006", "2 January, 2006", "January 2, 2006",
		"2 Jan 2006", "Jan 2 2006", "2006-01-02"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.Format("2006-01-02"), t.Year()
		}
	}
	if m := yearRE.FindString(s); m != "" {
		year, _ = strconv.Atoi(m)
	}
	return "", year
}
