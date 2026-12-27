// Package torznab is the Torznab/Newznab source (RSS 2.0 + extensions): Jackett, Prowlarr,
// NZBHydra, or any indexer speaking the protocol. Requests go through a core.Fetcher, so
// Cloudflare-protected indexers work through trawl.
package torznab

import (
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/macklus/arrgo/internal/kit/fetch"

	"github.com/macklus/arrgo/internal/core"
)

// Source polls and searches one Torznab or Newznab endpoint.
type Source struct {
	ID         int64
	Label      string
	URL        string // endpoint: ".../api" (appended when missing)
	APIKey     string
	Categories []int
	Usenet     bool // Newznab: releases are NZB files
	Fetch      core.Fetcher

	mu   sync.Mutex
	caps *Caps
}

var _ core.Source = (*Source)(nil)

func (s *Source) Name() string {
	if s.Label != "" {
		return s.Label
	}
	return "torznab"
}

func (s *Source) endpoint() string {
	u := strings.TrimSpace(s.URL)
	if strings.HasSuffix(strings.TrimRight(u, "/"), "/api") {
		return strings.TrimRight(u, "/")
	}
	if !strings.HasSuffix(u, "/") {
		u += "/"
	}
	return u + "api"
}

// Caps lists what the indexer supports.
type Caps struct {
	Search      bool
	MovieSearch []string // supported params: q, imdbid, tmdbid
	TVSearch    []string // q, season, ep, tvdbid, imdbid
	MusicSearch []string
	BookSearch  []string
	Categories  []int
}

type capsXML struct {
	XMLName   xml.Name `xml:"caps"`
	Searching struct {
		Search      capsMode `xml:"search"`
		TVSearch    capsMode `xml:"tv-search"`
		MovieSearch capsMode `xml:"movie-search"`
		MusicSearch capsMode `xml:"music-search"`
		AudioSearch capsMode `xml:"audio-search"`
		BookSearch  capsMode `xml:"book-search"`
	} `xml:"searching"`
	Categories struct {
		Category []struct {
			ID     int `xml:"id,attr"`
			Subcat []struct {
				ID int `xml:"id,attr"`
			} `xml:"subcat"`
		} `xml:"category"`
	} `xml:"categories"`
}

type capsMode struct {
	Available       string `xml:"available,attr"`
	SupportedParams string `xml:"supportedParams,attr"`
}

func (m capsMode) params() []string {
	if m.Available != "yes" {
		return nil
	}
	ps := strings.Split(m.SupportedParams, ",")
	if len(ps) == 1 && ps[0] == "" {
		return []string{"q"}
	}
	return ps
}

// Caps fetches (once) the capabilities of the indexer.
func (s *Source) Caps(ctx context.Context) (*Caps, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.caps != nil {
		return s.caps, nil
	}
	body, err := s.get(ctx, url.Values{"t": {"caps"}})
	if err != nil {
		return nil, err
	}
	var cx capsXML
	if err := xml.Unmarshal(body, &cx); err != nil {
		return nil, fmt.Errorf("%s caps: %w", s.Name(), err)
	}
	c := &Caps{Search: cx.Searching.Search.Available == "yes",
		MovieSearch: cx.Searching.MovieSearch.params(), TVSearch: cx.Searching.TVSearch.params(),
		MusicSearch: append(cx.Searching.MusicSearch.params(), cx.Searching.AudioSearch.params()...),
		BookSearch:  cx.Searching.BookSearch.params()}
	for _, cat := range cx.Categories.Category {
		c.Categories = append(c.Categories, cat.ID)
		for _, sc := range cat.Subcat {
			c.Categories = append(c.Categories, sc.ID)
		}
	}
	s.caps = c
	return c, nil
}

func (s *Source) get(ctx context.Context, v url.Values) ([]byte, error) {
	if s.APIKey != "" {
		v.Set("apikey", s.APIKey)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.endpoint()+"?"+v.Encode(), nil)
	if err != nil {
		return nil, err
	}
	f := s.Fetch
	if f == nil {
		f = plain{}
	}
	resp, err := f.Do(ctx, req)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", s.Name(), err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", s.Name(), err)
	}
	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusServiceUnavailable {
		return nil, &core.RetryAfterError{After: core.RetryAfter(resp.Header.Get("Retry-After"), time.Minute), Err: fmt.Errorf("%s: HTTP %d", s.Name(), resp.StatusCode)}
	}
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("%s: HTTP %d", s.Name(), resp.StatusCode)
	}
	var e struct {
		XMLName     xml.Name `xml:"error"`
		Code        string   `xml:"code,attr"`
		Description string   `xml:"description,attr"`
	}
	if xml.Unmarshal(body, &e) == nil && e.XMLName.Local == "error" {
		return nil, fmt.Errorf("%s: indexer error %s: %s", s.Name(), e.Code, e.Description)
	}
	return body, nil
}

type plain struct{}

func (plain) Do(ctx context.Context, req *http.Request) (*http.Response, error) {
	resp, err := (&http.Client{Timeout: 60 * time.Second}).Do(req.WithContext(ctx))
	return resp, fetch.RedactErr(err)
}

type rssXML struct {
	Channel struct {
		Items []itemXML `xml:"item"`
	} `xml:"channel"`
}

type itemXML struct {
	Title     string   `xml:"title"`
	GUID      string   `xml:"guid"`
	Link      string   `xml:"link"`
	Comments  string   `xml:"comments"`
	PubDate   string   `xml:"pubDate"`
	Size      int64    `xml:"size"`
	Category  []string `xml:"category"`
	Enclosure struct {
		URL    string `xml:"url,attr"`
		Length int64  `xml:"length,attr"`
		Type   string `xml:"type,attr"`
	} `xml:"enclosure"`
	Attrs []struct {
		Name  string `xml:"name,attr"`
		Value string `xml:"value,attr"`
	} `xml:"attr"`
}

// ParseRSS turns a Torznab/Newznab/RSS document into items. usenet marks NZB references.
func ParseRSS(body []byte, sourceID int64, usenet bool) ([]core.Item, error) {
	var doc rssXML
	if err := xml.Unmarshal(body, &doc); err != nil {
		return nil, fmt.Errorf("parse rss: %w", err)
	}
	out := make([]core.Item, 0, len(doc.Channel.Items))
	for _, x := range doc.Channel.Items {
		it := core.Item{SourceID: sourceID, Title: strings.TrimSpace(x.Title), GUID: strings.TrimSpace(x.GUID),
			Size: x.Size, InfoURL: x.Comments}
		attrs := map[string]string{}
		for _, a := range x.Attrs {
			if _, dup := attrs[a.Name]; !dup || a.Name != "category" {
				attrs[a.Name] = a.Value
			}
			if a.Name == "category" && it.Category == 0 {
				it.Category, _ = strconv.Atoi(a.Value)
			}
		}
		if it.Size == 0 {
			it.Size = x.Enclosure.Length
		}
		if it.Size == 0 {
			it.Size, _ = strconv.ParseInt(attrs["size"], 10, 64)
		}
		if it.Category == 0 && len(x.Category) > 0 {
			it.Category, _ = strconv.Atoi(x.Category[0])
		}
		it.Seeders, _ = strconv.Atoi(attrs["seeders"])
		if t, err := parseDate(x.PubDate); err == nil {
			it.PublishedAt = t
		}
		link := x.Enclosure.URL
		if link == "" {
			link = x.Link
		}
		switch {
		case attrs["magneturl"] != "":
			it.Ref = core.SourceRef(attrs["magneturl"])
		case strings.HasPrefix(link, "magnet:"):
			it.Ref = core.SourceRef(link)
		case usenet || strings.Contains(x.Enclosure.Type, "nzb"):
			it.Ref = core.SourceRef("nzb+" + link)
		case link != "":
			it.Ref = core.SourceRef("torrent+" + link)
		}
		if it.GUID == "" {
			it.GUID = string(it.Ref)
		}
		if it.Title == "" || it.Ref == "" {
			continue
		}
		out = append(out, it)
	}
	return out, nil
}

func parseDate(s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	for _, layout := range []string{time.RFC1123Z, time.RFC1123, "Mon, 2 Jan 2006 15:04:05 -0700", "Mon, 2 Jan 2006 15:04:05 MST", time.RFC3339} {
		if t, err := time.Parse(layout, s); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("bad date %q", s)
}

func (s *Source) cats() string {
	parts := make([]string, len(s.Categories))
	for i, c := range s.Categories {
		parts[i] = strconv.Itoa(c)
	}
	return strings.Join(parts, ",")
}

// Poll fetches the latest releases. The cursor is the newest publication time seen (unix);
// older items are skipped so a poll only returns what is new.
func (s *Source) Poll(ctx context.Context, cursor string) ([]core.Item, string, error) {
	v := url.Values{"t": {"search"}, "extended": {"1"}, "limit": {"100"}}
	if c := s.cats(); c != "" {
		v.Set("cat", c)
	}
	body, err := s.get(ctx, v)
	if err != nil {
		return nil, cursor, err
	}
	items, err := ParseRSS(body, s.ID, s.Usenet)
	if err != nil {
		return nil, cursor, err
	}
	items = SafeLinks(items, s.URL)
	last, _ := strconv.ParseInt(cursor, 10, 64)
	newest := last
	out := items[:0]
	for _, it := range items {
		ts := it.PublishedAt.Unix()
		if it.PublishedAt.IsZero() || ts >= last {
			out = append(out, it)
		}
		if ts > newest {
			newest = ts
		}
	}
	return out, strconv.FormatInt(newest, 10), nil
}

// backfillPage is the page size of Backfill.
const backfillPage = 100

// Backfill pages through everything the indexer returns for an empty search, newest
// first; the token is the offset. Indexers that ignore offsets repeat the first page:
// the indexer manager stops when a page brings nothing new.
func (s *Source) Backfill(ctx context.Context, token string) ([]core.Item, string, error) {
	off, _ := strconv.Atoi(token)
	v := url.Values{"t": {"search"}, "extended": {"1"}, "limit": {strconv.Itoa(backfillPage)}, "offset": {strconv.Itoa(off)}}
	if c := s.cats(); c != "" {
		v.Set("cat", c)
	}
	body, err := s.get(ctx, v)
	if err != nil {
		return nil, token, err
	}
	items, err := ParseRSS(body, s.ID, s.Usenet)
	if err != nil {
		return nil, token, err
	}
	if len(items) == 0 {
		return nil, "", nil
	}
	next := strconv.Itoa(off + len(items))
	return SafeLinks(items, s.URL), next, nil
}

var _ core.Backfiller = (*Source)(nil)

func has(params []string, p string) bool {
	for _, v := range params {
		if strings.TrimSpace(v) == p {
			return true
		}
	}
	return false
}

// Search runs an active search using the best mode the indexer supports.
func (s *Source) Search(ctx context.Context, q core.Query) ([]core.Item, error) {
	caps, err := s.Caps(ctx)
	if err != nil {
		caps = &Caps{Search: true}
	}
	v := url.Values{"extended": {"1"}, "limit": {"100"}}
	text := strings.TrimSpace(q.Text)
	switch {
	case q.Kind == core.KindMovie && len(caps.MovieSearch) > 0:
		v.Set("t", "movie")
		v.Set("cat", "2000")
		usedID := false
		if id := q.IDs["imdb"]; id != "" && has(caps.MovieSearch, "imdbid") {
			v.Set("imdbid", strings.TrimPrefix(id, "tt"))
			usedID = true
		}
		if id := q.IDs["tmdb"]; id != "" && has(caps.MovieSearch, "tmdbid") {
			v.Set("tmdbid", id)
			usedID = true
		}
		if !usedID {
			v.Set("q", strings.TrimSpace(fmt.Sprintf("%s %s", text, yearStr(q.Year))))
		}
	case q.Kind == core.KindTV && len(caps.TVSearch) > 0:
		v.Set("t", "tvsearch")
		v.Set("cat", "5000")
		if id := q.IDs["tvdb"]; id != "" && has(caps.TVSearch, "tvdbid") {
			v.Set("tvdbid", id)
		} else {
			v.Set("q", text)
		}
		if q.Season > 0 {
			v.Set("season", strconv.Itoa(q.Season))
		}
		if q.Episode > 0 {
			v.Set("ep", strconv.Itoa(q.Episode))
		}
	case q.Kind == core.KindMusic && len(caps.MusicSearch) > 0:
		v.Set("t", "music")
		v.Set("cat", "3000")
		v.Set("q", text)
	case q.Kind == core.KindBook && len(caps.BookSearch) > 0:
		v.Set("t", "book")
		v.Set("cat", "7000")
		v.Set("q", text)
	case q.Kind == core.KindGame:
		// No game search mode in Newznab: a plain search in the console and PC categories.
		v.Set("t", "search")
		v.Set("cat", "1000,4000")
		v.Set("q", text)
	default:
		v.Set("t", "search")
		v.Set("q", strings.TrimSpace(fmt.Sprintf("%s %s", text, yearStr(q.Year))))
		if q.Kind == core.KindTV && q.Season > 0 {
			sq := fmt.Sprintf("S%02d", q.Season)
			if q.Episode > 0 {
				sq += fmt.Sprintf("E%02d", q.Episode)
			}
			v.Set("q", text+" "+sq)
		}
	}
	body, err := s.get(ctx, v)
	if err != nil {
		return nil, err
	}
	items, err := ParseRSS(body, s.ID, s.Usenet)
	return SafeLinks(items, s.URL), err
}

// SafeLinks drops the items whose download link a remote source points into the local
// network (fetch.LinkOK).
func SafeLinks(items []core.Item, source string) []core.Item {
	out := items[:0]
	for _, it := range items {
		if fetch.LinkOK(string(it.Ref), source) {
			out = append(out, it)
		}
	}
	return out
}

func yearStr(y int) string {
	if y <= 0 {
		return ""
	}
	return strconv.Itoa(y)
}

// Test checks that the endpoint answers with valid caps.
func (s *Source) Test(ctx context.Context) error {
	s.mu.Lock()
	s.caps = nil
	s.mu.Unlock()
	_, err := s.Caps(ctx)
	return err
}
