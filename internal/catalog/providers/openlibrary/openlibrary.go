// Package openlibrary resolves books (works) with the Open Library API.
package openlibrary

import (
	"context"
	"encoding/json"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/macklus/arrgo/internal/catalog"
	"github.com/macklus/arrgo/internal/core"
)

// DefaultURL is the Open Library site.
const DefaultURL = "https://openlibrary.org"

// Client is the Open Library provider (books).
type Client struct {
	BaseURL string
	G       *catalog.JSONGetter
}

// New returns a client.
// Limit spaces the calls 10% below Open Library's limit for clients that send no contact
// e-mail (1 a second; 3 with one). arrgo's User-Agent carries none: it is the same for every
// installation and an owner's address must not travel to third parties unasked.
var Limit = catalog.Below(1)

func New(base string, cache catalog.Cache) *Client {
	if base == "" {
		base = DefaultURL
	}
	return &Client{BaseURL: strings.TrimRight(base, "/"), G: &catalog.JSONGetter{Name: "openlibrary", Cache: cache, Interval: Limit}}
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

// DumpWork reads the JSON column of a works dump line. author resolves an author key
// ("/authors/OL23919A") to a name. ok is false for records that are not usable works.
func DumpWork(raw []byte, author func(key string) string) (e core.Entity, hasCover bool, ok bool) {
	var w struct {
		Key              string          `json:"key"`
		Title            string          `json:"title"`
		Subtitle         string          `json:"subtitle"`
		Covers           []int           `json:"covers"`
		FirstPublishDate string          `json:"first_publish_date"`
		Description      json.RawMessage `json:"description"`
		Authors          []struct {
			Author json.RawMessage `json:"author"`
		} `json:"authors"`
	}
	if err := json.Unmarshal(raw, &w); err != nil || w.Key == "" || strings.TrimSpace(w.Title) == "" {
		return e, false, false
	}
	e = core.Entity{Kind: core.KindBook, Title: strings.TrimSpace(w.Title), IDs: map[string]string{"olid": olid(w.Key)}, Extra: map[string]string{}}
	if n := len(w.FirstPublishDate); n >= 4 {
		e.Year, _ = strconv.Atoi(w.FirstPublishDate[n-4:])
	}
	for _, c := range w.Covers {
		if c > 0 {
			e.ImageRefs = map[string]string{"poster": "https://covers.openlibrary.org/b/id/" + strconv.Itoa(c) + "-M.jpg"}
			hasCover = true
			break
		}
	}
	for _, a := range w.Authors {
		// {"author": {"key": "/authors/OL1A"}} or, in old records, {"author": "/authors/OL1A"}.
		var ref struct {
			Key string `json:"key"`
		}
		key := ""
		if json.Unmarshal(a.Author, &ref) == nil {
			key = ref.Key
		} else {
			_ = json.Unmarshal(a.Author, &key)
		}
		if key != "" && author != nil {
			if name := author(key); name != "" {
				e.Extra["author"] = name
				break
			}
		}
	}
	return e, hasCover, true
}
