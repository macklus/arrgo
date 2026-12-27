// Package site reads a web site that lists downloads (a tracker, a forum, a blog) with CSS
// selectors, so a new site needs no code: its address, where the latest releases and the
// search results are, and which elements hold the title, the link and the download.
//
// The address is one field: when a site moves to another domain only that field changes.
// Requests go through the shared fetcher, which passes Cloudflare challenges and captchas
// through the solver (trawl) when it can.
package site

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/andybalholm/cascadia"
	"golang.org/x/net/html"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/kit/fetch"
)

// Layout says where a site lists its releases and how to read them.
type Layout struct {
	Latest string // path of the latest releases, e.g. "/torrents?page={page}" ("" = search only)
	Search string // path of a search, e.g. "/search?q={query}" ("" = no search)
	// CSS selectors. Item selects one release; the others are relative to it. Link is the
	// release page (its href is the release's identity); Download is the magnet, .torrent or
	// file link, on the item or, with Detail, on the release page.
	Item, Title, Link, Download, Size, Date string
	Detail                                  bool
}

// Source reads one site.
type Source struct {
	ID      int64
	Label   string
	BaseURL string // https://site.example — the only thing to change when the site moves
	Layout  Layout
	Fetch   core.Fetcher
	// MaxDetail bounds the release pages read in one poll (Detail layouts).
	MaxDetail int
}

var _ core.Source = (*Source)(nil)

func (s *Source) Name() string {
	if s.Label != "" {
		return s.Label
	}
	return "site"
}

// Check validates the layout's selectors and paths.
func (l Layout) Check() error {
	if l.Latest == "" && l.Search == "" {
		return errors.New("set the latest releases path, the search path or both")
	}
	if l.Item == "" || l.Download == "" {
		return errors.New("the item and download selectors are required")
	}
	for _, sel := range []string{l.Item, l.Title, l.Link, l.Download, l.Size, l.Date} {
		if sel == "" {
			continue
		}
		if _, err := cascadia.ParseGroup(sel); err != nil {
			return fmt.Errorf("selector %q: %w", sel, err)
		}
	}
	return nil
}

// Poll reads the first page of the latest releases. The cursor is the identity (link) of the
// newest release seen: releases after it in the list are not read again.
func (s *Source) Poll(ctx context.Context, cursor string) ([]core.Item, string, error) {
	if s.Layout.Latest == "" {
		return nil, cursor, nil // search-only site
	}
	items, err := s.read(ctx, expand(s.Layout.Latest, "", 1), cursor)
	if err != nil {
		return nil, cursor, err
	}
	next := cursor
	if len(items) > 0 {
		next = items[0].GUID
	}
	return items, next, nil
}

// Backfill reads the latest releases page by page (Load all). The token is the page number.
func (s *Source) Backfill(ctx context.Context, token string) ([]core.Item, string, error) {
	if s.Layout.Latest == "" || !strings.Contains(s.Layout.Latest, "{page}") {
		return nil, "", nil
	}
	page, _ := strconv.Atoi(token)
	page = max(page, 1)
	items, err := s.read(ctx, expand(s.Layout.Latest, "", page), "")
	if err != nil || len(items) == 0 {
		return items, "", err
	}
	return items, strconv.Itoa(page + 1), nil
}

// Search runs the site's own search.
func (s *Source) Search(ctx context.Context, q core.Query) ([]core.Item, error) {
	if s.Layout.Search == "" {
		return nil, core.ErrUnsupported
	}
	text := q.Text
	if q.Year > 0 && q.Kind == core.KindMovie {
		text += " " + strconv.Itoa(q.Year)
	}
	return s.read(ctx, expand(s.Layout.Search, text, 1), "")
}

// Test reads the latest releases (or a search) and expects at least one release.
func (s *Source) Test(ctx context.Context) error {
	if err := s.Layout.Check(); err != nil {
		return err
	}
	var items []core.Item
	var err error
	if s.Layout.Latest != "" {
		items, err = s.read(ctx, expand(s.Layout.Latest, "", 1), "")
	} else {
		items, err = s.read(ctx, expand(s.Layout.Search, "the", 1), "")
	}
	if err != nil {
		return err
	}
	if len(items) == 0 {
		return errors.New("no releases found: check the selectors")
	}
	return nil
}

func expand(path, query string, page int) string {
	r := strings.NewReplacer("{query}", url.QueryEscape(query), "{page}", strconv.Itoa(page))
	return r.Replace(path)
}

// read fetches a listing and turns its items into releases, stopping at stop (a GUID).
func (s *Source) read(ctx context.Context, path, stop string) ([]core.Item, error) {
	base, err := url.Parse(strings.TrimRight(s.BaseURL, "/") + "/")
	if err != nil || base.Host == "" {
		return nil, fmt.Errorf("%s: invalid address %q", s.Name(), s.BaseURL)
	}
	page, err := base.Parse(strings.TrimLeft(path, "/"))
	if err != nil {
		return nil, err
	}
	doc, err := s.get(ctx, page.String())
	if err != nil {
		return nil, err
	}
	sel, err := compile(s.Layout)
	if err != nil {
		return nil, err
	}
	var out []core.Item
	details := 0
	for _, n := range cascadia.QueryAll(doc, sel.item) {
		it := core.Item{SourceID: s.ID, Size: parseSize(text(first(n, sel.size)))}
		link := attr(first(n, sel.link), "href")
		if link == "" {
			link = attr(first(n, sel.download), "href")
		}
		if link == "" {
			continue
		}
		info, err := page.Parse(link)
		if err != nil {
			continue
		}
		if !fetch.LinkOK(info.String(), s.BaseURL) {
			continue // a remote site's link into the local network: never fetched
		}
		it.InfoURL, it.GUID = info.String(), info.RequestURI()
		if it.GUID == stop {
			break
		}
		it.Title = strings.TrimSpace(text(first(n, sel.title)))
		if it.Title == "" {
			it.Title = strings.TrimSpace(text(first(n, sel.link)))
		}
		if d := strings.TrimSpace(text(first(n, sel.date))); d != "" {
			it.PublishedAt = parseDate(d)
		}
		dl := attr(first(n, sel.download), "href")
		if s.Layout.Detail {
			if s.MaxDetail > 0 && details >= s.MaxDetail {
				break
			}
			details++
			ddoc, err := s.get(ctx, it.InfoURL)
			if err != nil {
				return out, err
			}
			dl = attr(first(ddoc, sel.download), "href")
			if it.Size == 0 {
				it.Size = parseSize(text(first(ddoc, sel.size)))
			}
		}
		if dl == "" || it.Title == "" {
			continue
		}
		it.Ref = Ref(info, dl)
		if !fetch.LinkOK(string(it.Ref), s.BaseURL) {
			continue // a remote site's link into the local network
		}
		out = append(out, it)
	}
	return out, nil
}

// Ref turns a download link into a reference the download router understands: magnets as
// they are, .torrent links for the torrent client, anything else as a direct download.
func Ref(page *url.URL, link string) core.SourceRef {
	if strings.HasPrefix(link, "magnet:") {
		return core.SourceRef(link)
	}
	u, err := page.Parse(link)
	if err != nil {
		return ""
	}
	if strings.HasSuffix(strings.ToLower(u.Path), ".torrent") {
		return core.SourceRef("torrent+" + u.String())
	}
	return core.SourceRef(u.String())
}

func (s *Source) get(ctx context.Context, u string) (*html.Node, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	resp, err := s.Fetch.Do(ctx, req)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", s.Name(), err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusTooManyRequests {
		return nil, &core.RetryAfterError{After: time.Hour, Err: fmt.Errorf("%s: HTTP 429", s.Name())}
	}
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("%s: HTTP %d", s.Name(), resp.StatusCode)
	}
	return html.Parse(io.LimitReader(resp.Body, 16<<20))
}

type selectors struct{ item, title, link, download, size, date cascadia.Matcher }

func compile(l Layout) (selectors, error) {
	var out selectors
	for _, p := range []struct {
		dst *cascadia.Matcher
		src string
	}{{&out.item, l.Item}, {&out.title, l.Title}, {&out.link, l.Link}, {&out.download, l.Download}, {&out.size, l.Size}, {&out.date, l.Date}} {
		if p.src == "" {
			continue
		}
		sel, err := cascadia.ParseGroup(p.src)
		if err != nil {
			return out, fmt.Errorf("selector %q: %w", p.src, err)
		}
		*p.dst = sel
	}
	if out.item == nil || out.download == nil {
		return out, errors.New("the item and download selectors are required")
	}
	return out, nil
}

func first(n *html.Node, sel cascadia.Matcher) *html.Node {
	if n == nil || sel == nil {
		return nil
	}
	return cascadia.Query(n, sel)
}

func attr(n *html.Node, key string) string {
	if n == nil {
		return ""
	}
	for _, a := range n.Attr {
		if a.Key == key {
			return strings.TrimSpace(a.Val)
		}
	}
	return ""
}

func text(n *html.Node) string {
	if n == nil {
		return ""
	}
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return strings.Join(strings.Fields(b.String()), " ")
}

// parseSize reads "1.4 GB", "700 MiB", "1,2 GB"... (0 when unknown).
func parseSize(s string) int64 {
	f := strings.Fields(strings.ReplaceAll(strings.TrimSpace(s), ",", "."))
	if len(f) == 0 {
		return 0
	}
	num, unit := f[0], ""
	if len(f) > 1 {
		unit = f[1]
	} else if i := strings.IndexFunc(num, func(r rune) bool { return (r < '0' || r > '9') && r != '.' }); i > 0 {
		num, unit = num[:i], num[i:]
	}
	v, err := strconv.ParseFloat(num, 64)
	if err != nil {
		return 0
	}
	mult := map[string]float64{"b": 1, "kb": 1e3, "kib": 1 << 10, "mb": 1e6, "mib": 1 << 20, "gb": 1e9, "gib": 1 << 30, "tb": 1e12, "tib": 1 << 40}
	return int64(v * mult[strings.ToLower(unit)])
}

func parseDate(s string) time.Time {
	for _, layout := range []string{time.RFC3339, "2006-01-02 15:04:05", "2006-01-02 15:04", "2006-01-02", "02/01/2006", "02-01-2006", "Jan 2, 2006", "2 Jan 2006"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t
		}
	}
	return time.Time{}
}
