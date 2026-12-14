// Package hardcover resolves books with the Hardcover GraphQL API.
package hardcover

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/metadata"
)

// DefaultURL is the Hardcover GraphQL endpoint.
const DefaultURL = "https://api.hardcover.app/v1/graphql"

// Info describes the provider for Settings → Providers.
var Info = metadata.Info{
	Name:      "hardcover",
	Label:     "Hardcover",
	Kinds:     []core.MediaKind{core.KindBook},
	Role:      metadata.RoleSearch,
	About:     "Searches Hardcover's community book catalogue, strong on series (name and position), genres and covers for modern fiction.",
	SignupURL: "https://hardcover.app/account/api",
	Terms:     "Free account token, 60 requests a minute and 5,000 a day; the API is in beta and tokens expire or may be reset. Its data may not be used to train public or commercial language models.",
	Fields: []metadata.Field{
		{Name: "token", Label: "API token", Help: "From hardcover.app → Settings → Hardcover API → New API Key. Read access to public data is enough.", Secret: true, Required: true},
	},
}

// Client is the Hardcover provider (books). Ids are Hardcover numeric book ids.
type Client struct {
	URL  string
	G    *metadata.JSONGetter
	cred metadata.Creds
}

// New returns a client; the token is read at call time.
func New(base string, cache metadata.Cache, cred metadata.Creds) *Client {
	if base == "" {
		base = DefaultURL
	}
	g := &metadata.JSONGetter{Name: Info.Name, Cache: cache, Interval: time.Second}
	g.Auth = func(r *http.Request) {
		tok := strings.TrimSpace(cred("token"))
		if !strings.HasPrefix(strings.ToLower(tok), "bearer ") {
			tok = "Bearer " + tok
		}
		r.Header.Set("Authorization", tok)
	}
	// GraphQL reports errors with HTTP 200: return them and keep them out of the cache.
	g.Check = func(b []byte) error {
		var res struct {
			Errors []gqlError `json:"errors"`
		}
		if json.Unmarshal(b, &res) == nil && len(res.Errors) > 0 {
			return fmt.Errorf("%s: %s", Info.Name, res.Errors[0].Message)
		}
		return nil
	}
	return &Client{URL: base, G: g, cred: cred}
}

var (
	_ core.MetadataProvider = (*Client)(nil)
	_ core.IDKeyer          = (*Client)(nil)
)

func (c *Client) Name() string            { return Info.Name }
func (c *Client) Kinds() []core.MediaKind { return Info.Kinds }
func (c *Client) IDKey() string           { return Info.Name }

type gqlError struct {
	Message string `json:"message"`
}

func (c *Client) query(ctx context.Context, q string, vars map[string]any, ttl time.Duration, data any) error {
	if c.cred("token") == "" {
		return metadata.ErrNotConfigured
	}
	var res struct {
		Data   json.RawMessage `json:"data"`
		Errors []gqlError      `json:"errors"`
	}
	if err := c.G.Post(ctx, c.URL, map[string]any{"query": q, "variables": vars}, ttl, &res); err != nil {
		return err
	}
	if len(res.Errors) > 0 {
		return fmt.Errorf("%s: %s", Info.Name, res.Errors[0].Message)
	}
	if err := json.Unmarshal(res.Data, data); err != nil {
		return fmt.Errorf("%s: %w", Info.Name, err)
	}
	return nil
}

// flexID accepts ids sent as JSON strings (search documents) or numbers.
type flexID string

func (f *flexID) UnmarshalJSON(b []byte) error {
	*f = flexID(strings.Trim(string(bytes.TrimSpace(b)), `"`))
	return nil
}

type image struct {
	URL string `json:"url"`
}

type seriesRef struct {
	Position *float64 `json:"position"`
	Featured bool     `json:"featured"`
	Series   *struct {
		Name string `json:"name"`
	} `json:"series"`
}

// doc is a book in the search index (Typesense).
type doc struct {
	ID                flexID     `json:"id"`
	Title             string     `json:"title"`
	AuthorNames       []string   `json:"author_names"`
	ReleaseYear       int        `json:"release_year"`
	Description       string     `json:"description"`
	ISBNs             []string   `json:"isbns"`
	Image             *image     `json:"image"`
	FeaturedSeries    *seriesRef `json:"featured_series"`
	Genres            []string   `json:"genres"`
	Pages             int        `json:"pages"`
	AlternativeTitles []string   `json:"alternative_titles"`
}

func newEntity(id, title string) core.Entity {
	return core.Entity{Kind: core.KindBook, Title: title, IDs: map[string]string{Info.Name: id}, Extra: map[string]string{}}
}

func setSeries(e *core.Entity, s *seriesRef) {
	if s == nil || s.Series == nil || s.Series.Name == "" {
		return
	}
	e.Extra["series"] = s.Series.Name
	if s.Position != nil {
		e.Extra["series_position"] = strconv.FormatFloat(*s.Position, 'f', -1, 64)
	}
}

func setList(e *core.Entity, key, sep string, vals []string) {
	var out []string
	for _, v := range vals {
		if v = strings.TrimSpace(v); v != "" && v != e.Title {
			out = append(out, v)
		}
	}
	if len(out) > 0 {
		e.Extra[key] = strings.Join(out, sep)
	}
}

func (d doc) entity() core.Entity {
	e := newEntity(string(d.ID), d.Title)
	e.Year, e.Overview = d.ReleaseYear, d.Description
	if len(d.AuthorNames) > 0 {
		e.Extra["author"] = d.AuthorNames[0]
	}
	if isbn := pickISBN(d.ISBNs); isbn != "" {
		e.IDs["isbn"] = isbn
	}
	if d.Image != nil && d.Image.URL != "" {
		e.ImageRefs = map[string]string{"poster": d.Image.URL}
	}
	setSeries(&e, d.FeaturedSeries)
	setList(&e, "genres", ", ", d.Genres)
	setList(&e, "alt_titles", "|", d.AlternativeTitles)
	if d.Pages > 0 {
		e.Extra["pages"] = strconv.Itoa(d.Pages)
	}
	return e
}

// pickISBN prefers an ISBN-13.
func pickISBN(isbns []string) string {
	for _, s := range isbns {
		if len(s) == 13 {
			return s
		}
	}
	if len(isbns) > 0 {
		return isbns[0]
	}
	return ""
}

const searchQuery = `query Search($q: String!) {
  search(query: $q, query_type: "Book", per_page: 20, page: 1) { results }
}`

// Lookup searches books; "Author - Title" searches both (the index covers titles, authors,
// series and ISBNs), and "hardcover:<id>" returns that book.
func (c *Client) Lookup(ctx context.Context, q core.Query) ([]core.Entity, error) {
	text := strings.TrimSpace(q.Text)
	if id, ok := strings.CutPrefix(text, Info.Name+":"); ok {
		e, err := c.Get(ctx, core.KindBook, id)
		if err != nil {
			return nil, err
		}
		return []core.Entity{*e}, nil
	}
	if isbn := q.IDs["isbn"]; isbn != "" {
		text = isbn
	} else if author, title, ok := strings.Cut(text, " - "); ok {
		text = strings.TrimSpace(title) + " " + strings.TrimSpace(author)
	}
	if text == "" {
		return nil, nil
	}
	var data struct {
		Search struct {
			Results struct {
				Hits []struct {
					Document doc `json:"document"`
				} `json:"hits"`
			} `json:"results"`
		} `json:"search"`
	}
	if err := c.query(ctx, searchQuery, map[string]any{"q": text}, 24*time.Hour, &data); err != nil {
		return nil, err
	}
	hits := data.Search.Results.Hits
	out := make([]core.Entity, 0, len(hits))
	for _, h := range hits {
		if h.Document.ID != "" {
			out = append(out, h.Document.entity())
		}
	}
	return out, nil
}

const bookQuery = `query Book($id: Int!) {
  books(where: {id: {_eq: $id}}, limit: 1) {
    id title subtitle description release_year pages alternative_titles cached_tags
    image { url }
    contributions(limit: 5) { contribution author { name } }
    book_series { position featured series { name } }
    default_physical_edition { isbn_13 isbn_10 pages publisher { name } language { code2 } }
    default_ebook_edition { isbn_13 isbn_10 publisher { name } language { code2 } }
  }
}`

type edition struct {
	ISBN13    string `json:"isbn_13"`
	ISBN10    string `json:"isbn_10"`
	Pages     int    `json:"pages"`
	Publisher *struct {
		Name string `json:"name"`
	} `json:"publisher"`
	Language *struct {
		Code2 string `json:"code2"`
	} `json:"language"`
}

type book struct {
	ID                int             `json:"id"`
	Title             string          `json:"title"`
	Description       string          `json:"description"`
	ReleaseYear       int             `json:"release_year"`
	Pages             int             `json:"pages"`
	AlternativeTitles json.RawMessage `json:"alternative_titles"`
	CachedTags        json.RawMessage `json:"cached_tags"`
	Image             *image          `json:"image"`
	Contributions     []struct {
		Contribution string `json:"contribution"`
		Author       *struct {
			Name string `json:"name"`
		} `json:"author"`
	} `json:"contributions"`
	BookSeries []seriesRef `json:"book_series"`
	Physical   *edition    `json:"default_physical_edition"`
	Ebook      *edition    `json:"default_ebook_edition"`
}

// Get returns one book by its Hardcover id, with its series, author and default edition.
func (c *Client) Get(ctx context.Context, _ core.MediaKind, id string) (*core.Entity, error) {
	n, err := strconv.Atoi(strings.TrimSpace(id))
	if err != nil {
		return nil, fmt.Errorf("%s: invalid id %q: %w", Info.Name, id, core.ErrNotFound)
	}
	var data struct {
		Books []book `json:"books"`
	}
	if err := c.query(ctx, bookQuery, map[string]any{"id": n}, 7*24*time.Hour, &data); err != nil {
		return nil, err
	}
	if len(data.Books) == 0 {
		return nil, fmt.Errorf("%s: %w", Info.Name, core.ErrNotFound)
	}
	b := data.Books[0]
	e := newEntity(strconv.Itoa(b.ID), b.Title)
	e.Year, e.Overview = b.ReleaseYear, b.Description
	if b.Image != nil && b.Image.URL != "" {
		e.ImageRefs = map[string]string{"poster": b.Image.URL}
	}
	for _, ct := range b.Contributions {
		if ct.Author != nil && (ct.Contribution == "" || strings.EqualFold(ct.Contribution, "author")) {
			e.Extra["author"] = ct.Author.Name
			break
		}
	}
	if len(b.BookSeries) > 0 {
		pick := &b.BookSeries[0]
		for i := range b.BookSeries {
			if b.BookSeries[i].Featured {
				pick = &b.BookSeries[i]
				break
			}
		}
		setSeries(&e, pick)
	}
	var alts []string
	_ = json.Unmarshal(b.AlternativeTitles, &alts)
	setList(&e, "alt_titles", "|", alts)
	setList(&e, "genres", ", ", genres(b.CachedTags))
	pages := b.Pages
	for _, ed := range []*edition{b.Physical, b.Ebook} {
		if ed == nil {
			continue
		}
		if e.IDs["isbn"] == "" {
			if isbn := pickISBN(nonEmpty(ed.ISBN13, ed.ISBN10)); isbn != "" {
				e.IDs["isbn"] = isbn
			}
		}
		if pages == 0 {
			pages = ed.Pages
		}
		if ed.Publisher != nil && ed.Publisher.Name != "" && e.Extra["publisher"] == "" {
			e.Extra["publisher"] = ed.Publisher.Name
		}
		if ed.Language != nil && ed.Language.Code2 != "" && e.Extra["language"] == "" {
			e.Extra["language"] = ed.Language.Code2
		}
	}
	if pages > 0 {
		e.Extra["pages"] = strconv.Itoa(pages)
	}
	return &e, nil
}

func nonEmpty(vals ...string) []string {
	var out []string
	for _, v := range vals {
		if v != "" {
			out = append(out, v)
		}
	}
	return out
}

// genres reads the genre names of cached_tags: {"Genre": [{"tag": "Fantasy"}, ...], ...}.
func genres(raw json.RawMessage) []string {
	var tags map[string][]struct {
		Tag string `json:"tag"`
	}
	if json.Unmarshal(raw, &tags) != nil {
		return nil
	}
	var out []string
	for _, t := range tags["Genre"] {
		out = append(out, t.Tag)
	}
	if len(out) > 5 {
		out = out[:5]
	}
	return out
}
