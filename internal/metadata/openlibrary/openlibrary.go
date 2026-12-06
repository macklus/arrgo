// Package openlibrary resolves books (works) with the Open Library API.
package openlibrary

import (
	"context"
	"encoding/json"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/metadata"
)

// DefaultURL is the Open Library site.
const DefaultURL = "https://openlibrary.org"

// Client is the Open Library provider (books).
type Client struct {
	BaseURL string
	G       *metadata.JSONGetter
}

// New returns a client.
func New(base string, cache metadata.Cache) *Client {
	if base == "" {
		base = DefaultURL
	}
	return &Client{BaseURL: strings.TrimRight(base, "/"), G: &metadata.JSONGetter{Name: "openlibrary", Cache: cache, Interval: 200 * time.Millisecond}}
}

var _ core.MetadataProvider = (*Client)(nil)

func (c *Client) Name() string            { return "openlibrary" }
func (c *Client) Kinds() []core.MediaKind { return []core.MediaKind{core.KindBook} }

type doc struct {
	Key              string   `json:"key"` // /works/OL45883W
	Title            string   `json:"title"`
	AuthorName       []string `json:"author_name"`
	FirstPublishYear int      `json:"first_publish_year"`
	ISBN             []string `json:"isbn"`
	CoverI           int      `json:"cover_i"`
}

func olid(key string) string { return strings.TrimPrefix(key, "/works/") }

func (d doc) entity() core.Entity {
	e := core.Entity{Kind: core.KindBook, Title: d.Title, Year: d.FirstPublishYear, IDs: map[string]string{"olid": olid(d.Key)}, Extra: map[string]string{}}
	if len(d.AuthorName) > 0 {
		e.Extra["author"] = d.AuthorName[0]
	}
	if len(d.ISBN) > 0 {
		e.IDs["isbn"] = d.ISBN[0]
	}
	if d.CoverI > 0 {
		e.ImageRefs = map[string]string{"poster": "https://covers.openlibrary.org/b/id/" + strconv.Itoa(d.CoverI) + "-M.jpg"}
	}
	return e
}

// Lookup searches works; "Author - Title" searches both fields, "olid:<id>" by id.
func (c *Client) Lookup(ctx context.Context, q core.Query) ([]core.Entity, error) {
	text := strings.TrimSpace(q.Text)
	if id, ok := strings.CutPrefix(text, "olid:"); ok {
		e, err := c.Get(ctx, core.KindBook, id)
		if err != nil {
			return nil, err
		}
		return []core.Entity{*e}, nil
	}
	v := url.Values{"fields": {"key,title,author_name,first_publish_year,isbn,cover_i"}, "limit": {"20"}}
	if author, title, ok := strings.Cut(text, " - "); ok {
		v.Set("author", author)
		v.Set("title", title)
	} else {
		v.Set("q", text)
	}
	var res struct {
		Docs []doc `json:"docs"`
	}
	if err := c.G.Get(ctx, c.BaseURL+"/search.json?"+v.Encode(), 24*time.Hour, &res); err != nil {
		return nil, err
	}
	out := make([]core.Entity, 0, len(res.Docs))
	for _, d := range res.Docs {
		out = append(out, d.entity())
	}
	return out, nil
}

// Get returns one work with its first author.
func (c *Client) Get(ctx context.Context, _ core.MediaKind, id string) (*core.Entity, error) {
	var w struct {
		Key              string          `json:"key"`
		Title            string          `json:"title"`
		Description      json.RawMessage `json:"description"`
		Covers           []int           `json:"covers"`
		FirstPublishDate string          `json:"first_publish_date"`
		Authors          []struct {
			Author struct {
				Key string `json:"key"`
			} `json:"author"`
		} `json:"authors"`
	}
	if err := c.G.Get(ctx, c.BaseURL+"/works/"+url.PathEscape(id)+".json", 7*24*time.Hour, &w); err != nil {
		return nil, err
	}
	e := core.Entity{Kind: core.KindBook, Title: w.Title, IDs: map[string]string{"olid": olid(w.Key)}, Extra: map[string]string{}}
	var desc struct {
		Value string `json:"value"`
	}
	if json.Unmarshal(w.Description, &desc) == nil && desc.Value != "" {
		e.Overview = desc.Value
	} else {
		_ = json.Unmarshal(w.Description, &e.Overview)
	}
	if len(w.Covers) > 0 && w.Covers[0] > 0 {
		e.ImageRefs = map[string]string{"poster": "https://covers.openlibrary.org/b/id/" + strconv.Itoa(w.Covers[0]) + "-M.jpg"}
	}
	if n := len(w.FirstPublishDate); n >= 4 {
		e.Year, _ = strconv.Atoi(w.FirstPublishDate[n-4:])
	}
	if len(w.Authors) > 0 {
		var a struct {
			Name string `json:"name"`
		}
		if err := c.G.Get(ctx, c.BaseURL+w.Authors[0].Author.Key+".json", 30*24*time.Hour, &a); err == nil {
			e.Extra["author"] = a.Name
		}
	}
	// The search index knows the first publication year when the work record does not.
	if e.Year == 0 || e.IDs["isbn"] == "" {
		if res, err := c.Lookup(ctx, core.Query{Kind: core.KindBook, Text: e.Extra["author"] + " - " + e.Title}); err == nil {
			for _, r := range res {
				if r.IDs["olid"] == e.IDs["olid"] {
					if e.Year == 0 {
						e.Year = r.Year
					}
					if r.IDs["isbn"] != "" {
						e.IDs["isbn"] = r.IDs["isbn"]
					}
				}
			}
		}
	}
	return &e, nil
}
