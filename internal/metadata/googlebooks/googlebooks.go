// Package googlebooks resolves books (volumes) with the Google Books API v1.
package googlebooks

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/metadata"
)

// DefaultURL is the Google Books API.
const DefaultURL = "https://www.googleapis.com/books/v1"

// Info describes the provider for Settings → Providers.
var Info = metadata.Info{
	Name:      "googlebooks",
	Label:     "Google Books",
	Kinds:     []core.MediaKind{core.KindBook},
	Role:      metadata.RoleSearch,
	About:     "Searches Google's book catalogue: titles, authors, descriptions, ISBNs, page counts, categories and covers, with good coverage of recent and non-English editions.",
	SignupURL: "https://console.cloud.google.com/apis/library/books.googleapis.com",
	Terms:     "Works without a key on a small shared quota; a free API key (Google Cloud project with the Books API enabled) gives 1,000 requests a day by default. Google APIs Terms of Service apply.",
	Fields: []metadata.Field{
		{Name: "api_key", Label: "API key", Help: "Optional. A Google Cloud API key with the Books API enabled.", Secret: true},
	},
}

// Client is the Google Books provider (books). Ids are Google volume ids.
type Client struct {
	BaseURL string
	G       *metadata.JSONGetter
}

// New returns a client; cred is read at call time.
func New(base string, cache metadata.Cache, cred metadata.Creds) *Client {
	if base == "" {
		base = DefaultURL
	}
	g := &metadata.JSONGetter{Name: Info.Name, Cache: cache, Interval: 500 * time.Millisecond}
	g.Auth = func(r *http.Request) {
		if k := cred("api_key"); k != "" {
			q := r.URL.Query()
			q.Set("key", k)
			r.URL.RawQuery = q.Encode()
		}
	}
	return &Client{BaseURL: strings.TrimRight(base, "/"), G: g}
}

var (
	_ core.MetadataProvider = (*Client)(nil)
	_ core.IDKeyer          = (*Client)(nil)
)

func (c *Client) Name() string            { return Info.Name }
func (c *Client) Kinds() []core.MediaKind { return Info.Kinds }
func (c *Client) IDKey() string           { return Info.Name }

type volume struct {
	ID         string `json:"id"`
	VolumeInfo struct {
		Title               string   `json:"title"`
		Subtitle            string   `json:"subtitle"`
		Authors             []string `json:"authors"`
		Publisher           string   `json:"publisher"`
		PublishedDate       string   `json:"publishedDate"`
		Description         string   `json:"description"`
		IndustryIdentifiers []struct {
			Type       string `json:"type"`
			Identifier string `json:"identifier"`
		} `json:"industryIdentifiers"`
		PageCount  int      `json:"pageCount"`
		Categories []string `json:"categories"`
		ImageLinks struct {
			Thumbnail      string `json:"thumbnail"`
			SmallThumbnail string `json:"smallThumbnail"`
		} `json:"imageLinks"`
		Language string `json:"language"`
	} `json:"volumeInfo"`
}

func (v volume) entity() core.Entity {
	vi := v.VolumeInfo
	e := core.Entity{Kind: core.KindBook, Title: vi.Title, Overview: stripTags(vi.Description),
		IDs: map[string]string{Info.Name: v.ID}, Extra: map[string]string{}}
	if len(vi.PublishedDate) >= 4 {
		e.Year, _ = strconv.Atoi(vi.PublishedDate[:4])
	}
	if len(vi.Authors) > 0 {
		e.Extra["author"] = vi.Authors[0]
	}
	for _, typ := range []string{"ISBN_13", "ISBN_10"} {
		for _, id := range vi.IndustryIdentifiers {
			if id.Type == typ && e.IDs["isbn"] == "" {
				e.IDs["isbn"] = id.Identifier
			}
		}
	}
	if img := first(vi.ImageLinks.Thumbnail, vi.ImageLinks.SmallThumbnail); img != "" {
		e.ImageRefs = map[string]string{"poster": strings.Replace(img, "http://", "https://", 1)}
	}
	if vi.Subtitle != "" {
		e.Extra["alt_titles"] = vi.Title + ": " + vi.Subtitle
	}
	if g := genres(vi.Categories); g != "" {
		e.Extra["genres"] = g
	}
	if vi.PageCount > 0 {
		e.Extra["pages"] = strconv.Itoa(vi.PageCount)
	}
	if vi.Publisher != "" {
		e.Extra["publisher"] = vi.Publisher
	}
	if vi.Language != "" {
		e.Extra["language"] = vi.Language
	}
	return e
}

func first(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// genres turns categories such as "Fiction / Science Fiction / General" into unique names.
func genres(cats []string) string {
	var out []string
	seen := map[string]bool{}
	for _, c := range cats {
		for _, p := range strings.Split(c, "/") {
			p = strings.TrimSpace(p)
			if p == "" || strings.EqualFold(p, "General") || seen[strings.ToLower(p)] {
				continue
			}
			seen[strings.ToLower(p)] = true
			out = append(out, p)
		}
	}
	return strings.Join(out, ", ")
}

// stripTags removes the simple HTML (<p>, <b>, <br>) volume descriptions carry.
func stripTags(s string) string {
	var b strings.Builder
	in := false
	for _, r := range s {
		switch {
		case r == '<':
			in = true
		case r == '>' && in:
			in = false
		case !in:
			b.WriteRune(r)
		}
	}
	return strings.TrimSpace(b.String())
}

// Lookup searches volumes: "Author - Title" uses intitle:/inauthor:, an ISBN in q.IDs uses
// isbn:, and "googlebooks:<id>" returns that volume.
func (c *Client) Lookup(ctx context.Context, q core.Query) ([]core.Entity, error) {
	text := strings.TrimSpace(q.Text)
	if id, ok := strings.CutPrefix(text, Info.Name+":"); ok {
		e, err := c.Get(ctx, core.KindBook, id)
		if err != nil {
			return nil, err
		}
		return []core.Entity{*e}, nil
	}
	var terms string
	switch author, title, ok := strings.Cut(text, " - "); {
	case q.IDs["isbn"] != "":
		terms = "isbn:" + q.IDs["isbn"]
	case ok:
		terms = "intitle:" + strings.TrimSpace(title) + " inauthor:" + strings.TrimSpace(author)
	default:
		terms = text
	}
	if terms == "" {
		return nil, nil
	}
	v := url.Values{"q": {terms}, "printType": {"books"}, "maxResults": {"20"}}
	var res struct {
		Items []volume `json:"items"`
	}
	if err := c.G.Get(ctx, c.BaseURL+"/volumes?"+v.Encode(), 24*time.Hour, &res); err != nil {
		return nil, err
	}
	out := make([]core.Entity, 0, len(res.Items))
	for _, it := range res.Items {
		out = append(out, it.entity())
	}
	return out, nil
}

// Get returns one volume by its Google volume id.
func (c *Client) Get(ctx context.Context, _ core.MediaKind, id string) (*core.Entity, error) {
	var v volume
	if err := c.G.Get(ctx, c.BaseURL+"/volumes/"+url.PathEscape(id), 7*24*time.Hour, &v); err != nil {
		return nil, err
	}
	if v.ID == "" {
		return nil, core.ErrNotFound
	}
	e := v.entity()
	return &e, nil
}
