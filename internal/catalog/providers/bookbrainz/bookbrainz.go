// Package bookbrainz resolves books (works) with the BookBrainz API. Ids are work BBIDs
// (UUIDs); details such as author, ISBN, pages and publisher come from the work's editions.
package bookbrainz

import (
	"context"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/macklus/arrgo/internal/catalog"
	"github.com/macklus/arrgo/internal/core"
)

// DefaultURL is the BookBrainz API.
const DefaultURL = "https://api.bookbrainz.org/1"

// Info describes the provider for Settings → Metadata providers.
var Info = catalog.Info{
	Name:      "bookbrainz",
	Label:     "BookBrainz",
	Kinds:     []core.MediaKind{core.KindBook},
	Role:      catalog.RoleSearch,
	About:     "Searches BookBrainz, the open book database from the MusicBrainz team: works with their authors, series, translations and editions (ISBN, pages, publisher).",
	SignupURL: "",
	Terms:     "No key needed. Open data (CC0) run by the non-profit MetaBrainz Foundation; arrgo keeps to one request a second. Coverage is smaller than other catalogues and there are no covers or descriptions.",
}

// lookupDetails is how many search results get their editions read to know the author.
const lookupDetails = 3

// Client is the BookBrainz provider (books).
type Client struct {
	BaseURL string
	G       *catalog.JSONGetter
}

// New returns a client. BookBrainz needs no credentials; cred is accepted for the common
// constructor shape.
func New(base string, cache catalog.Cache, _ catalog.Creds) *Client {
	if base == "" {
		base = DefaultURL
	}
	return &Client{BaseURL: strings.TrimRight(base, "/"), G: &catalog.JSONGetter{Name: Info.Name, Cache: cache, Interval: time.Second}}
}

var (
	_ core.MetadataProvider = (*Client)(nil)
	_ core.IDKeyer          = (*Client)(nil)
)

func (c *Client) Name() string            { return Info.Name }
func (c *Client) Kinds() []core.MediaKind { return Info.Kinds }
func (c *Client) IDKey() string           { return Info.Name }

type alias struct {
	Name     string `json:"name"`
	Language string `json:"language"`
}

type editionEntity struct {
	BBID          string `json:"bbid"`
	AuthorCredits *struct {
		Names []struct {
			Name string `json:"name"`
		} `json:"names"`
	} `json:"authorCredits"`
	Languages        []string `json:"languages"`
	Pages            int      `json:"pages"`
	ReleaseEventDate string   `json:"releaseEventDate"`
	Publishers       []struct {
		Name string `json:"name"`
	} `json:"publishers"`
}

func (ed editionEntity) year() int {
	// "+001990-09-01"
	d := strings.TrimPrefix(ed.ReleaseEventDate, "+")
	if strings.HasPrefix(d, "-") {
		return 0
	}
	y, _ := strconv.Atoi(strings.SplitN(d, "-", 2)[0])
	return y
}

func newEntity(bbid, title, lang string) core.Entity {
	e := core.Entity{Kind: core.KindBook, Title: title, IDs: map[string]string{Info.Name: bbid}, Extra: map[string]string{}}
	if l := language(lang); l != "" {
		e.Extra["language"] = l
	}
	return e
}

// editions reads the work's editions and fills author, year, pages, publisher and language,
// returning the editions with the earliest first.
func (c *Client) editions(ctx context.Context, e *core.Entity, bbid string) []editionEntity {
	var res struct {
		Editions []struct {
			Entity editionEntity `json:"entity"`
		} `json:"editions"`
	}
	if err := c.G.Get(ctx, c.BaseURL+"/edition?work="+url.QueryEscape(bbid), 7*24*time.Hour, &res); err != nil {
		return nil
	}
	eds := make([]editionEntity, 0, len(res.Editions))
	for _, r := range res.Editions {
		eds = append(eds, r.Entity)
	}
	// Earliest dated edition first; undated ones last.
	for i := 1; i < len(eds); i++ {
		for j := i; j > 0 && earlier(eds[j], eds[j-1]); j-- {
			eds[j], eds[j-1] = eds[j-1], eds[j]
		}
	}
	for _, ed := range eds {
		if e.Extra["author"] == "" && ed.AuthorCredits != nil && len(ed.AuthorCredits.Names) > 0 {
			e.Extra["author"] = ed.AuthorCredits.Names[0].Name
		}
		if e.Year == 0 {
			e.Year = ed.year()
		}
		if e.Extra["pages"] == "" && ed.Pages > 0 {
			e.Extra["pages"] = strconv.Itoa(ed.Pages)
		}
		if e.Extra["publisher"] == "" && len(ed.Publishers) > 0 {
			e.Extra["publisher"] = ed.Publishers[0].Name
		}
		if e.Extra["language"] == "" && len(ed.Languages) > 0 {
			if l := language(ed.Languages[0]); l != "" {
				e.Extra["language"] = l
			}
		}
	}
	return eds
}

func earlier(a, b editionEntity) bool {
	ya, yb := a.year(), b.year()
	if ya == 0 || yb == 0 {
		return ya != 0
	}
	return a.ReleaseEventDate < b.ReleaseEventDate
}

// Lookup searches works by title; with "Author - Title" the first results get their
// editions read and those by another author are dropped. "bookbrainz:<bbid>" returns that work.
func (c *Client) Lookup(ctx context.Context, q core.Query) ([]core.Entity, error) {
	text := strings.TrimSpace(q.Text)
	if id, ok := strings.CutPrefix(text, Info.Name+":"); ok {
		e, err := c.Get(ctx, core.KindBook, id)
		if err != nil {
			return nil, err
		}
		return []core.Entity{*e}, nil
	}
	author, title, byAuthor := strings.Cut(text, " - ")
	if byAuthor {
		author, text = strings.TrimSpace(author), strings.TrimSpace(title)
	}
	if text == "" {
		return nil, nil
	}
	v := url.Values{"q": {text}, "type": {"work"}, "size": {"20"}}
	var res struct {
		SearchResult []struct {
			BBID         string   `json:"bbid"`
			EntityType   string   `json:"entityType"`
			DefaultAlias alias    `json:"defaultAlias"`
			Authors      []string `json:"authors"`
		} `json:"searchResult"`
	}
	if err := c.G.Get(ctx, c.BaseURL+"/search?"+v.Encode(), 24*time.Hour, &res); err != nil {
		return nil, err
	}
	out := make([]core.Entity, 0, len(res.SearchResult))
	for _, r := range res.SearchResult {
		if r.BBID == "" || (r.EntityType != "" && !strings.EqualFold(r.EntityType, "work")) {
			continue
		}
		e := newEntity(r.BBID, r.DefaultAlias.Name, r.DefaultAlias.Language)
		if len(r.Authors) > 0 {
			e.Extra["author"] = r.Authors[0]
		}
		out = append(out, e)
	}
	if !byAuthor || author == "" {
		return out, nil
	}
	var matched []core.Entity
	for i := range out {
		if i >= lookupDetails {
			break
		}
		c.editions(ctx, &out[i], out[i].IDs[Info.Name])
		if sameAuthor(out[i].Extra["author"], author) {
			matched = append(matched, out[i])
		}
	}
	if len(matched) > 0 {
		return matched, nil
	}
	return out, nil
}

func sameAuthor(a, b string) bool {
	a, b = strings.ToLower(strings.TrimSpace(a)), strings.ToLower(strings.TrimSpace(b))
	return a != "" && b != "" && (strings.Contains(a, b) || strings.Contains(b, a))
}

// Get returns one work by its BBID with author, year, ISBN, pages and publisher from its
// editions, its series and its other titles.
func (c *Client) Get(ctx context.Context, _ core.MediaKind, id string) (*core.Entity, error) {
	var w struct {
		BBID         string   `json:"bbid"`
		DefaultAlias alias    `json:"defaultAlias"`
		Languages    []string `json:"languages"`
	}
	if err := c.G.Get(ctx, c.BaseURL+"/work/"+url.PathEscape(id), 7*24*time.Hour, &w); err != nil {
		return nil, err
	}
	lang := w.DefaultAlias.Language
	if len(w.Languages) > 0 {
		lang = w.Languages[0]
	}
	e := newEntity(w.BBID, w.DefaultAlias.Name, lang)
	eds := c.editions(ctx, &e, w.BBID)
	for i, ed := range eds {
		if i >= 3 || e.IDs["isbn"] != "" {
			break
		}
		if isbn := c.isbn(ctx, ed.BBID); isbn != "" {
			e.IDs["isbn"] = isbn
		}
	}
	if e.Extra["author"] == "" {
		c.author(ctx, &e, w.BBID)
	}
	var series struct {
		Series []struct {
			Entity struct {
				DefaultAlias alias `json:"defaultAlias"`
			} `json:"entity"`
		} `json:"series"`
	}
	if c.G.Get(ctx, c.BaseURL+"/series?work="+url.QueryEscape(w.BBID), 7*24*time.Hour, &series) == nil && len(series.Series) > 0 {
		e.Extra["series"] = series.Series[0].Entity.DefaultAlias.Name
	}
	var aliases struct {
		Aliases []alias `json:"aliases"`
	}
	if c.G.Get(ctx, c.BaseURL+"/work/"+url.PathEscape(w.BBID)+"/aliases", 7*24*time.Hour, &aliases) == nil {
		var alts []string
		for _, a := range aliases.Aliases {
			if a.Name != "" && a.Name != e.Title {
				alts = append(alts, a.Name)
			}
		}
		if len(alts) > 0 {
			e.Extra["alt_titles"] = strings.Join(alts, "|")
		}
	}
	return &e, nil
}

// isbn returns an edition's ISBN-13 (else its ISBN-10) without hyphens.
func (c *Client) isbn(ctx context.Context, edition string) string {
	var res struct {
		Identifiers []struct {
			Type  string `json:"type"`
			Value string `json:"value"`
		} `json:"identifiers"`
	}
	if c.G.Get(ctx, c.BaseURL+"/edition/"+url.PathEscape(edition)+"/identifiers", 7*24*time.Hour, &res) != nil {
		return ""
	}
	for _, typ := range []string{"ISBN-13", "ISBN-10"} {
		for _, id := range res.Identifiers {
			if id.Type == typ {
				return strings.NewReplacer("-", "", " ", "").Replace(id.Value)
			}
		}
	}
	return ""
}

// author reads the writer from the work's relationships when no edition credits one.
func (c *Client) author(ctx context.Context, e *core.Entity, work string) {
	var rels struct {
		Relationships []struct {
			RelationshipTypeName string `json:"relationshipTypeName"`
			TargetBBID           string `json:"targetBbid"`
			TargetEntityType     string `json:"targetEntityType"`
		} `json:"relationships"`
	}
	if c.G.Get(ctx, c.BaseURL+"/work/"+url.PathEscape(work)+"/relationships", 7*24*time.Hour, &rels) != nil {
		return
	}
	for _, r := range rels.Relationships {
		if r.TargetEntityType != "author" || (r.RelationshipTypeName != "Writer" && r.RelationshipTypeName != "Author") {
			continue
		}
		var a struct {
			DefaultAlias alias `json:"defaultAlias"`
		}
		if c.G.Get(ctx, c.BaseURL+"/author/"+url.PathEscape(r.TargetBBID), 30*24*time.Hour, &a) == nil && a.DefaultAlias.Name != "" {
			e.Extra["author"] = a.DefaultAlias.Name
			return
		}
	}
}

// iso6393 maps BookBrainz's ISO 639-3 codes to ISO 639-1 for common languages.
var iso6393 = map[string]string{
	"eng": "en", "spa": "es", "fra": "fr", "deu": "de", "ita": "it", "por": "pt", "nld": "nl",
	"cat": "ca", "eus": "eu", "glg": "gl", "rus": "ru", "pol": "pl", "ces": "cs", "swe": "sv",
	"nor": "no", "nob": "nb", "dan": "da", "fin": "fi", "hun": "hu", "ron": "ro", "ell": "el",
	"tur": "tr", "jpn": "ja", "zho": "zh", "kor": "ko", "ara": "ar", "heb": "he", "hin": "hi",
	"ukr": "uk", "lat": "la",
}

// language returns an ISO 639-1 code when known, else the ISO 639-3 code ("" for "mul"/"und").
func language(code string) string {
	switch code {
	case "", "mul", "und", "zxx", "mis":
		return ""
	}
	if two, ok := iso6393[code]; ok {
		return two
	}
	return code
}
