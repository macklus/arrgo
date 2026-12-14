// Package discogs resolves albums with the Discogs database API.
//
// Ids live under Entity.IDs["discogs"] with a prefix that tells the two Discogs entities
// apart: "m<id>" is a master (the album across all its pressings, preferred) and "r<id>" a
// release without a master. A bare number is read as a master.
package discogs

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/metadata"
)

// DefaultURL is the Discogs API.
const DefaultURL = "https://api.discogs.com"

// Info describes the provider in Settings → Providers.
var Info = metadata.Info{
	Name:      "discogs",
	Label:     "Discogs",
	Kinds:     []core.MediaKind{core.KindMusic},
	Role:      metadata.RoleSearch,
	About:     "Finds albums in the Discogs database, strong on vinyl, independent and regional releases: cover, label, catalogue number, genres and styles.",
	SignupURL: "https://www.discogs.com/settings/developers",
	Terms:     "Free personal access token. 60 requests per minute. Credit Discogs as the source of the data; images and some data are restricted by the Discogs API Terms of Use.",
	Fields: []metadata.Field{{
		Name:     "token",
		Label:    "Personal access token",
		Help:     "Settings → Developers → Generate new token on discogs.com. Searching requires it.",
		Secret:   true,
		Required: true,
	}},
}

// Client is the Discogs provider (albums).
type Client struct {
	BaseURL string
	G       *metadata.JSONGetter
	cred    metadata.Creds
}

// New returns a client honouring the authenticated limit of 60 requests per minute.
func New(base string, cache metadata.Cache, cred metadata.Creds) *Client {
	if base == "" {
		base = DefaultURL
	}
	c := &Client{BaseURL: strings.TrimRight(base, "/"), cred: cred}
	c.G = &metadata.JSONGetter{Name: Info.Name, Cache: cache, Interval: time.Second, Auth: func(r *http.Request) {
		r.Header.Set("Authorization", "Discogs token="+c.cred("token"))
	}}
	return c
}

var (
	_ core.MetadataProvider = (*Client)(nil)
	_ core.IDKeyer          = (*Client)(nil)
)

func (c *Client) Name() string            { return Info.Name }
func (c *Client) Kinds() []core.MediaKind { return Info.Kinds }
func (c *Client) IDKey() string           { return Info.Name }

func (c *Client) configured() error {
	if c.cred == nil || c.cred("token") == "" {
		return metadata.ErrNotConfigured
	}
	return nil
}

type searchResult struct {
	ID         int      `json:"id"`
	Type       string   `json:"type"`
	MasterID   int      `json:"master_id"`
	Title      string   `json:"title"` // "Artist - Album"
	Year       string   `json:"year"`
	CoverImage string   `json:"cover_image"`
	Genre      []string `json:"genre"`
	Style      []string `json:"style"`
	Label      []string `json:"label"`
	Catno      string   `json:"catno"`
	Format     []string `json:"format"`
}

func (r searchResult) entity() core.Entity {
	id := "r" + strconv.Itoa(r.ID)
	if r.Type == "master" {
		id = "m" + strconv.Itoa(r.ID)
	} else if r.MasterID > 0 {
		id = "m" + strconv.Itoa(r.MasterID)
	}
	e := core.Entity{Kind: core.KindMusic, Title: r.Title, IDs: map[string]string{Info.Name: id}, Extra: map[string]string{}}
	if artist, album, ok := strings.Cut(r.Title, " - "); ok {
		e.Title, e.Extra["artist"] = album, cleanName(artist)
	}
	e.Year, _ = strconv.Atoi(r.Year)
	if r.CoverImage != "" && !strings.HasSuffix(r.CoverImage, "spacer.gif") {
		e.ImageRefs = map[string]string{"poster": r.CoverImage}
	}
	setGenres(e.Extra, r.Genre, r.Style)
	if len(r.Label) > 0 {
		e.Extra["label"] = r.Label[0]
	}
	if r.Catno != "" && r.Catno != "none" {
		e.Extra["catno"] = r.Catno
	}
	if t := albumType(r.Format); t != "" {
		e.Extra["type"] = t
	}
	return e
}

// Lookup searches masters ("Artist - Album" searches both fields), then releases when no
// master matches.
func (c *Client) Lookup(ctx context.Context, q core.Query) ([]core.Entity, error) {
	if err := c.configured(); err != nil {
		return nil, err
	}
	v := url.Values{"per_page": {"20"}}
	text := strings.TrimSpace(q.Text)
	if artist, album, ok := strings.Cut(text, " - "); ok {
		v.Set("artist", strings.TrimSpace(artist))
		v.Set("release_title", strings.TrimSpace(album))
	} else {
		v.Set("q", text)
	}
	if q.Year > 0 {
		v.Set("year", strconv.Itoa(q.Year))
	}
	for _, typ := range []string{"master", "release"} {
		v.Set("type", typ)
		var res struct {
			Results []searchResult `json:"results"`
		}
		if err := c.G.Get(ctx, c.BaseURL+"/database/search?"+v.Encode(), 24*time.Hour, &res); err != nil {
			return nil, err
		}
		seen := map[string]bool{}
		var out []core.Entity
		for _, r := range res.Results {
			e := r.entity()
			if id := e.IDs[Info.Name]; !seen[id] {
				seen[id] = true
				out = append(out, e)
			}
		}
		if len(out) > 0 {
			return out, nil
		}
	}
	return nil, nil
}

type artist struct {
	Name string `json:"name"`
	Join string `json:"join"`
}

type image struct {
	Type string `json:"type"`
	URI  string `json:"uri"`
}

type track struct {
	Type string `json:"type_"`
}

// detail is the shape shared by /masters/{id} and /releases/{id}.
type detail struct {
	ID          int      `json:"id"`
	Title       string   `json:"title"`
	Year        int      `json:"year"`
	MainRelease int      `json:"main_release"`
	Artists     []artist `json:"artists"`
	Genres      []string `json:"genres"`
	Styles      []string `json:"styles"`
	Images      []image  `json:"images"`
	Tracklist   []track  `json:"tracklist"`
	Labels      []struct {
		Name  string `json:"name"`
		Catno string `json:"catno"`
	} `json:"labels"`
	Formats []struct {
		Name         string   `json:"name"`
		Qty          string   `json:"qty"`
		Descriptions []string `json:"descriptions"`
	} `json:"formats"`
}

func (d detail) entity(id string) core.Entity {
	e := core.Entity{Kind: core.KindMusic, Title: d.Title, Year: d.Year, IDs: map[string]string{Info.Name: id}, Extra: map[string]string{}}
	var b strings.Builder
	for i, a := range d.Artists {
		b.WriteString(cleanName(a.Name))
		if i < len(d.Artists)-1 {
			if j := strings.TrimSpace(a.Join); j != "" && j != "," {
				b.WriteString(" " + j + " ")
			} else {
				b.WriteString(", ")
			}
		}
	}
	if b.Len() > 0 {
		e.Extra["artist"] = b.String()
	}
	setGenres(e.Extra, d.Genres, d.Styles)
	for _, im := range d.Images {
		if im.URI != "" && (im.Type == "primary" || e.ImageRefs == nil) {
			e.ImageRefs = map[string]string{"poster": im.URI}
		}
	}
	n := 0
	for _, t := range d.Tracklist {
		if t.Type == "" || t.Type == "track" {
			n++
		}
	}
	if n > 0 {
		e.Extra["tracks"] = strconv.Itoa(n)
	}
	d.release(e.Extra)
	return e
}

// release adds what only releases carry: label, catalogue number, type and discs.
func (d detail) release(extra map[string]string) {
	if len(d.Labels) > 0 {
		extra["label"] = d.Labels[0].Name
		if c := d.Labels[0].Catno; c != "" && c != "none" {
			extra["catno"] = c
		}
	}
	var descs []string
	for _, f := range d.Formats {
		descs = append(descs, f.Descriptions...)
		if q, _ := strconv.Atoi(f.Qty); q > 1 && extra["discs"] == "" {
			extra["discs"] = strconv.Itoa(q)
		}
	}
	if t := albumType(descs); t != "" {
		extra["type"] = t
	}
}

// Get returns a master ("m123" or "123", completed with its main release's label and
// format) or a release ("r456").
func (c *Client) Get(ctx context.Context, _ core.MediaKind, id string) (*core.Entity, error) {
	if err := c.configured(); err != nil {
		return nil, err
	}
	num := strings.TrimLeft(id, "mr")
	if _, err := strconv.Atoi(num); err != nil {
		return nil, core.ErrNotFound
	}
	if strings.HasPrefix(id, "r") {
		var d detail
		if err := c.G.Get(ctx, c.BaseURL+"/releases/"+num, 7*24*time.Hour, &d); err != nil {
			return nil, err
		}
		e := d.entity("r" + num)
		return &e, nil
	}
	var d detail
	if err := c.G.Get(ctx, c.BaseURL+"/masters/"+num, 7*24*time.Hour, &d); err != nil {
		return nil, err
	}
	e := d.entity("m" + num)
	if d.MainRelease > 0 {
		var r detail
		if err := c.G.Get(ctx, c.BaseURL+"/releases/"+strconv.Itoa(d.MainRelease), 7*24*time.Hour, &r); err == nil {
			r.release(e.Extra)
		}
	}
	return &e, nil
}

// suffix is the number Discogs appends to tell artists with the same name apart.
var suffix = regexp.MustCompile(`\s+\(\d+\)$`)

func cleanName(s string) string { return suffix.ReplaceAllString(strings.TrimSpace(s), "") }

func setGenres(extra map[string]string, lists ...[]string) {
	var all []string
	seen := map[string]bool{}
	for _, l := range lists {
		for _, g := range l {
			if g != "" && !seen[g] {
				seen[g] = true
				all = append(all, g)
			}
		}
	}
	if len(all) > 0 {
		extra["genres"] = strings.Join(all, ", ")
	}
}

// albumType picks the album type from Discogs format descriptions.
func albumType(descs []string) string {
	for _, want := range []string{"Single", "EP", "Compilation", "Album", "LP"} {
		for _, d := range descs {
			if strings.EqualFold(d, want) {
				if want == "LP" {
					return "Album"
				}
				return want
			}
		}
	}
	return ""
}
