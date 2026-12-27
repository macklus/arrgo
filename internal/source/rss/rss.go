// Package rss is a generic RSS source: any feed whose items link to torrents, magnets or NZBs.
// It has no active search.
package rss

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strconv"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/source/torznab"
)

// Source polls one RSS feed.
type Source struct {
	ID     int64
	Label  string
	URL    string
	Usenet bool
	Fetch  core.Fetcher
}

var _ core.Source = (*Source)(nil)

func (s *Source) Name() string {
	if s.Label != "" {
		return s.Label
	}
	return "rss"
}

// Poll fetches the feed; the cursor is the newest publication time seen.
func (s *Source) Poll(ctx context.Context, cursor string) ([]core.Item, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.URL, nil)
	if err != nil {
		return nil, cursor, err
	}
	resp, err := s.Fetch.Do(ctx, req)
	if err != nil {
		return nil, cursor, fmt.Errorf("%s: %w", s.Name(), err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, cursor, fmt.Errorf("%s: HTTP %d", s.Name(), resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return nil, cursor, err
	}
	items, err := torznab.ParseRSS(body, s.ID, s.Usenet)
	if err != nil {
		return nil, cursor, err
	}
	items = torznab.SafeLinks(items, s.URL)
	last, _ := strconv.ParseInt(cursor, 10, 64)
	newest := last
	out := items[:0]
	for _, it := range items {
		if it.PublishedAt.IsZero() || it.PublishedAt.Unix() >= last {
			out = append(out, it)
		}
		newest = max(newest, it.PublishedAt.Unix())
	}
	return out, strconv.FormatInt(newest, 10), nil
}

// Search is not supported by plain feeds.
func (s *Source) Search(context.Context, core.Query) ([]core.Item, error) {
	return nil, core.ErrUnsupported
}
