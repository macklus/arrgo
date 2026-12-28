// Package tmdb is the TMDB metadata provider (movies and TV) with answers cached in cache.db.
package tmdb

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/macklus/arrgo/internal/kit/fetch"

	"github.com/macklus/arrgo/internal/catalog"
	"github.com/macklus/arrgo/internal/core"
)

// DefaultURL is the TMDB v3 API base.
const DefaultURL = "https://api.themoviedb.org/3"

// ImageBase prefixes poster and backdrop paths (references only, never downloaded).
const ImageBase = "https://image.tmdb.org/t/p/"

// Client talks to the TMDB API.
type Client struct {
	BaseURL string
	Key     func() string // v3 API key or v4 read token; read on every call (editable in settings)
	HTTP    *http.Client
	Cache   catalog.Cache // nil = no cache
	// Called is incremented on every real API call (tests and metanode statistics).
	Called func()
	// Language is the library language ("es-ES", "fr"...; "" = none). Titles stay in the
	// provider's default language (releases are named like that); the translation goes to
	// Extra["local_title"] and the overview.
	Language func() string
}

var _ core.MetadataProvider = (*Client)(nil)

func (c *Client) Name() string { return "tmdb" }

func (c *Client) Kinds() []core.MediaKind { return []core.MediaKind{core.KindMovie, core.KindTV} }

// Configured reports whether a key is set.
func (c *Client) Configured() bool { return c.Key != nil && c.Key() != "" }

func (c *Client) get(ctx context.Context, path string, q url.Values, ttl time.Duration, out any) error {
	key := ""
	if c.Key != nil {
		key = c.Key()
	}
	if key == "" {
		return catalog.ErrNotConfigured
	}
	base := c.BaseURL
	if base == "" {
		base = DefaultURL
	}
	if q == nil {
		q = url.Values{}
	}
	cacheKey := "tmdb:" + path + "?" + q.Encode()
	if c.Cache != nil {
		if b, ok := c.Cache.Get(ctx, cacheKey); ok {
			return json.Unmarshal(b, out)
		}
	}
	bearer := strings.Count(key, ".") == 2 // v4 read access tokens are JWTs
	if !bearer {
		q.Set("api_key", key)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(base, "/")+path+"?"+q.Encode(), nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	if bearer {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	hc := c.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 20 * time.Second}
	}
	if c.Called != nil {
		c.Called()
	}
	resp, err := hc.Do(req)
	err = fetch.RedactErr(err)
	if err != nil {
		// A timeout or a cut connection; not when the caller gave up.
		if ctx.Err() == nil {
			err = &core.TemporaryError{Err: err}
		}
		return fmt.Errorf("tmdb %s: %w", path, err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		if ctx.Err() == nil {
			err = &core.TemporaryError{Err: err}
		}
		return fmt.Errorf("tmdb %s: %w", path, err)
	}
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return fmt.Errorf("tmdb %s: %w", path, core.ErrNotFound)
	case resp.StatusCode == http.StatusTooManyRequests:
		return &core.RetryAfterError{After: core.RetryAfter(resp.Header.Get("Retry-After"), time.Second), Err: fmt.Errorf("tmdb rate limit")}
	case resp.StatusCode >= 500:
		return fmt.Errorf("tmdb %s: %w", path, &core.TemporaryError{Err: fmt.Errorf("HTTP %d", resp.StatusCode)})
	case resp.StatusCode >= 400:
		return fmt.Errorf("tmdb %s: HTTP %d", path, resp.StatusCode)
	}
	if err := json.Unmarshal(b, out); err != nil {
		return fmt.Errorf("tmdb %s: %w", path, err)
	}
	if c.Cache != nil {
		_ = c.Cache.Put(ctx, cacheKey, b, ttl)
	}
	return nil
}

type searchResult struct {
	ID            int64  `json:"id"`
	Title         string `json:"title"`
	Name          string `json:"name"`
	OriginalTitle string `json:"original_title"`
	OriginalName  string `json:"original_name"`
	OriginalLang  string `json:"original_language"`
	ReleaseDate   string `json:"release_date"`
	FirstAirDate  string `json:"first_air_date"`
	Overview      string `json:"overview"`
	PosterPath    string `json:"poster_path"`
	BackdropPath  string `json:"backdrop_path"`
}

func year(date string) int {
	if len(date) < 4 {
		return 0
	}
	y, _ := strconv.Atoi(date[:4])
	return y
}

func images(poster, backdrop string) map[string]string {
	m := map[string]string{}
	if poster != "" {
		m["poster"] = ImageBase + "w342" + poster
	}
	if backdrop != "" {
		m["fanart"] = ImageBase + "w1280" + backdrop
	}
	return m
}

func (r searchResult) entity(kind core.MediaKind) core.Entity {
	e := core.Entity{Kind: kind, Overview: r.Overview, IDs: map[string]string{"tmdb": strconv.FormatInt(r.ID, 10)},
		ImageRefs: images(r.PosterPath, r.BackdropPath), Extra: map[string]string{}}
	if kind == core.KindTV {
		e.Title, e.Year = r.Name, year(r.FirstAirDate)
		if r.OriginalName != r.Name {
			e.Extra["original_title"] = r.OriginalName
		}
	} else {
		e.Title, e.Year = r.Title, year(r.ReleaseDate)
		if r.OriginalTitle != r.Title {
			e.Extra["original_title"] = r.OriginalTitle
		}
	}
	return e
}

// Lookup searches movies or series by text (and year). "tmdb:123" or "imdb:tt123" look up by id.
func (c *Client) Lookup(ctx context.Context, q core.Query) ([]core.Entity, error) {
	text := strings.TrimSpace(q.Text)
	if strings.HasPrefix(text, "tmdb:") {
		e, err := c.Get(ctx, q.Kind, strings.TrimPrefix(text, "tmdb:"))
		if err != nil {
			return nil, err
		}
		return []core.Entity{*e}, nil
	}
	if strings.HasPrefix(text, "imdb:") || strings.HasPrefix(text, "tt") {
		return c.findIMDb(ctx, q.Kind, strings.TrimPrefix(text, "imdb:"))
	}
	path, yearKey := "/search/movie", "year"
	if q.Kind == core.KindTV {
		path, yearKey = "/search/tv", "first_air_date_year"
	}
	v := url.Values{"query": {text}, "include_adult": {"false"}}
	if q.Year > 0 {
		v.Set(yearKey, strconv.Itoa(q.Year))
	}
	search := func(lang string) ([]searchResult, error) {
		w := url.Values{}
		for k, vs := range v {
			w[k] = vs
		}
		if lang != "" {
			w.Set("language", lang)
		}
		var res struct {
			Results []searchResult `json:"results"`
		}
		err := c.get(ctx, path, w, 24*time.Hour, &res)
		return res.Results, err
	}
	lang := strings.TrimSpace(q.Language)
	if prefix, _, _ := strings.Cut(lang, "-"); lang == "" || strings.EqualFold(prefix, "en") {
		res, err := search("")
		if err != nil {
			return nil, err
		}
		out := make([]core.Entity, 0, len(res))
		for _, r := range res {
			out = append(out, r.entity(q.Kind))
		}
		return out, nil
	}
	// In the language asked for, and in TMDB's default (English) at once: Title stays the
	// default one (what releases are usually named), the translation goes to local_title.
	// Both answers are cached for a day.
	var local []searchResult
	var localErr error
	done := make(chan struct{})
	go func() {
		defer close(done)
		local, localErr = search(lang)
	}()
	base, err := search("")
	<-done
	if err != nil && localErr != nil {
		return nil, err
	}
	byID := make(map[int64]searchResult, len(local))
	for _, r := range local {
		byID[r.ID] = r
	}
	seen := map[int64]bool{}
	out := make([]core.Entity, 0, len(base)+len(local))
	for _, r := range base {
		seen[r.ID] = true
		e := r.entity(q.Kind)
		if l, ok := byID[r.ID]; ok {
			setLocal(&e, l.translated(q.Kind, lang), lang)
		}
		out = append(out, e)
	}
	// Found only by their translated title ("El padrino"): their default title is unknown.
	for _, r := range local {
		if seen[r.ID] {
			continue
		}
		e := r.entity(q.Kind)
		setLocal(&e, r.translated(q.Kind, lang), lang)
		out = append(out, e)
	}
	return out, nil
}

// translated is the title of a result searched in lang, "" when TMDB has no translation in
// that language and answered with the original title instead.
func (r searchResult) translated(kind core.MediaKind, lang string) string {
	title, orig := r.Title, r.OriginalTitle
	if kind == core.KindTV {
		title, orig = r.Name, r.OriginalName
	}
	prefix, _, _ := strings.Cut(lang, "-")
	if title == "" || title == orig && !strings.EqualFold(r.OriginalLang, prefix) {
		return ""
	}
	return title
}

func setLocal(e *core.Entity, title, lang string) {
	if title == "" || title == e.Title {
		return
	}
	e.Extra["local_title"], e.Extra["local_language"] = title, lang
}

func (c *Client) findIMDb(ctx context.Context, kind core.MediaKind, imdb string) ([]core.Entity, error) {
	var res struct {
		Movie []searchResult `json:"movie_results"`
		TV    []searchResult `json:"tv_results"`
	}
	if err := c.get(ctx, "/find/"+url.PathEscape(imdb), url.Values{"external_source": {"imdb_id"}}, 7*24*time.Hour, &res); err != nil {
		return nil, err
	}
	src := res.Movie
	if kind == core.KindTV {
		src = res.TV
	}
	var out []core.Entity
	for _, r := range src {
		out = append(out, r.entity(kind))
	}
	return out, nil
}

// translations is TMDB's list of translated titles and overviews.
type translations struct {
	Translations []struct {
		Country  string `json:"iso_3166_1"`
		Language string `json:"iso_639_1"`
		Data     struct {
			Title    string `json:"title"`
			Name     string `json:"name"`
			Overview string `json:"overview"`
		} `json:"data"`
	} `json:"translations"`
}

// pick returns the title and overview for lang ("es-ES" exact, else any "es").
func (t translations) pick(lang string) (title, overview string) {
	l, region, _ := strings.Cut(lang, "-")
	best := -1
	for i, tr := range t.Translations {
		if !strings.EqualFold(tr.Language, l) {
			continue
		}
		if best < 0 || region != "" && strings.EqualFold(tr.Country, region) {
			best = i
		}
	}
	if best < 0 {
		return "", ""
	}
	d := t.Translations[best].Data
	title = d.Title
	if title == "" {
		title = d.Name
	}
	return strings.TrimSpace(title), strings.TrimSpace(d.Overview)
}

func (c *Client) language() string {
	if c.Language == nil {
		return ""
	}
	return strings.TrimSpace(c.Language())
}

// localize sets the translated title and overview of the configured language.
func (c *Client) localize(e *core.Entity, t translations) {
	lang := c.language()
	if lang == "" {
		return
	}
	title, overview := t.pick(lang)
	if title != "" {
		e.Extra["local_title"] = title
		e.Extra["local_language"] = lang
	}
	if overview != "" {
		e.Overview = overview
	}
}

// LocalTitle returns the title of a movie or series in the configured language ("" when
// there is no translation or no language).
func (c *Client) LocalTitle(ctx context.Context, kind core.MediaKind, id string) (string, error) {
	lang := c.language()
	if lang == "" {
		return "", nil
	}
	path := "/movie/"
	if kind == core.KindTV {
		path = "/tv/"
	}
	var t translations
	if err := c.get(ctx, path+url.PathEscape(id)+"/translations", nil, 7*24*time.Hour, &t); err != nil {
		return "", err
	}
	title, _ := t.pick(lang)
	return title, nil
}

type movieDetails struct {
	searchResult
	Translations      translations `json:"translations"`
	Runtime           int          `json:"runtime"`
	Status            string       `json:"status"`
	IMDbID            string       `json:"imdb_id"`
	AlternativeTitles struct {
		Titles []struct {
			Title string `json:"title"`
		} `json:"titles"`
	} `json:"alternative_titles"`
	ReleaseDates releaseDates `json:"release_dates"`
	Collection   *struct {
		Name string `json:"name"`
	} `json:"belongs_to_collection"`
}

// releaseDates is TMDB's list of release dates of a movie, by country and type.
type releaseDates struct {
	Results []struct {
		Country string `json:"iso_3166_1"`
		Dates   []struct {
			Date string `json:"release_date"` // 2026-01-10T00:00:00.000Z
			Type int    `json:"type"`         // 1 premiere, 2 limited, 3 theatrical, 4 digital, 5 physical, 6 TV
		} `json:"release_dates"`
	} `json:"results"`
}

// dates keeps, per country, the first theatrical (else limited theatrical), digital and
// physical release.
func (r releaseDates) dates() core.ReleaseDates {
	out := core.ReleaseDates{}
	first := func(cur *string, d string) {
		if *cur == "" || d < *cur {
			*cur = d
		}
	}
	for _, c := range r.Results {
		cc := strings.ToUpper(strings.TrimSpace(c.Country))
		if len(cc) != 2 {
			continue
		}
		var cr core.CountryRelease
		limited := ""
		for _, d := range c.Dates {
			if len(d.Date) < 10 {
				continue
			}
			day := d.Date[:10]
			switch d.Type {
			case 2:
				first(&limited, day)
			case 3:
				first(&cr.Theatrical, day)
			case 4:
				first(&cr.Digital, day)
			case 5:
				first(&cr.Physical, day)
			}
		}
		if cr.Theatrical == "" {
			cr.Theatrical = limited
		}
		if cr != (core.CountryRelease{}) {
			out[cc] = cr
		}
	}
	return out
}

// ReleaseDates returns the release dates of a movie in every country TMDB knows.
func (c *Client) ReleaseDates(ctx context.Context, id string) (core.ReleaseDates, error) {
	var r releaseDates
	if err := c.get(ctx, "/movie/"+url.PathEscape(id)+"/release_dates", nil, 7*24*time.Hour, &r); err != nil {
		return nil, err
	}
	return r.dates(), nil
}

type tvDetails struct {
	searchResult
	Translations translations `json:"translations"`
	Status       string       `json:"status"`
	EpisodeRun   []int        `json:"episode_run_time"`
	ExternalIDs  struct {
		IMDbID string `json:"imdb_id"`
		TVDBID int64  `json:"tvdb_id"`
	} `json:"external_ids"`
	AlternativeTitles struct {
		Results []struct {
			Title string `json:"title"`
		} `json:"results"`
	} `json:"alternative_titles"`
	Seasons []struct {
		SeasonNumber int `json:"season_number"`
		EpisodeCount int `json:"episode_count"`
	} `json:"seasons"`
	Genres []struct {
		Name string `json:"name"`
	} `json:"genres"`
}

type seasonDetails struct {
	Episodes []struct {
		EpisodeNumber int    `json:"episode_number"`
		SeasonNumber  int    `json:"season_number"`
		Name          string `json:"name"`
		AirDate       string `json:"air_date"`
		Overview      string `json:"overview"`
	} `json:"episodes"`
}

// Get returns one movie, or one series with all its episodes as Children.
func (c *Client) Get(ctx context.Context, kind core.MediaKind, id string) (*core.Entity, error) {
	if kind == core.KindTV {
		return c.getTV(ctx, id)
	}
	var d movieDetails
	if err := c.get(ctx, "/movie/"+url.PathEscape(id), url.Values{"append_to_response": {"alternative_titles,translations,release_dates"}}, 7*24*time.Hour, &d); err != nil {
		return nil, err
	}
	e := d.entity(core.KindMovie)
	c.localize(&e, d.Translations)
	if d.IMDbID != "" {
		e.IDs["imdb"] = d.IMDbID
	}
	if d.Runtime > 0 {
		e.Extra["runtime"] = strconv.Itoa(d.Runtime)
	}
	e.Extra["status"] = d.Status
	e.Extra["release_date"] = d.ReleaseDate
	if d.Collection != nil && d.Collection.Name != "" {
		e.Extra["collection"] = d.Collection.Name // {collection} in folder names
	}
	if rd := d.ReleaseDates.dates().Encode(); rd != "" {
		e.Extra[core.ExtraReleaseDates] = rd
	}
	var alts []string
	for _, t := range d.AlternativeTitles.Titles {
		alts = append(alts, t.Title)
	}
	if len(alts) > 0 {
		e.Extra["alt_titles"] = strings.Join(alts, "|")
	}
	return &e, nil
}

func (c *Client) getTV(ctx context.Context, id string) (*core.Entity, error) {
	var d tvDetails
	if err := c.get(ctx, "/tv/"+url.PathEscape(id), url.Values{"append_to_response": {"external_ids,alternative_titles,translations"}}, 24*time.Hour, &d); err != nil {
		return nil, err
	}
	e := d.entity(core.KindTV)
	c.localize(&e, d.Translations)
	if d.ExternalIDs.IMDbID != "" {
		e.IDs["imdb"] = d.ExternalIDs.IMDbID
	}
	if d.ExternalIDs.TVDBID > 0 {
		e.IDs["tvdb"] = strconv.FormatInt(d.ExternalIDs.TVDBID, 10)
	}
	e.Extra["status"] = d.Status
	if len(d.EpisodeRun) > 0 {
		e.Extra["runtime"] = strconv.Itoa(d.EpisodeRun[0])
	}
	for _, g := range d.Genres {
		if g.Name == "Animation" {
			e.Extra["genre_animation"] = "true"
		}
	}
	var alts []string
	for _, t := range d.AlternativeTitles.Results {
		alts = append(alts, t.Title)
	}
	if len(alts) > 0 {
		e.Extra["alt_titles"] = strings.Join(alts, "|")
	}
	abs := 0
	for _, s := range d.Seasons {
		var sd seasonDetails
		if err := c.get(ctx, fmt.Sprintf("/tv/%s/season/%d", url.PathEscape(id), s.SeasonNumber), nil, 24*time.Hour, &sd); err != nil {
			return nil, err
		}
		for _, ep := range sd.Episodes {
			child := core.Entity{Kind: core.KindTV, Title: ep.Name, Season: ep.SeasonNumber, Episode: ep.EpisodeNumber,
				Overview: ep.Overview, Year: year(ep.AirDate), Extra: map[string]string{"air_date": ep.AirDate}}
			if ep.SeasonNumber > 0 {
				abs++
				child.Extra["absolute"] = strconv.Itoa(abs)
			}
			e.Children = append(e.Children, child)
		}
	}
	return &e, nil
}
