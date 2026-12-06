package metadata

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/macklus/arrgo/internal/core"
)

// UserAgent identifies arrgo to public metadata APIs (MusicBrainz requires one). It carries
// no personal data.
const UserAgent = "arrgo/1 ( https://github.com/macklus/arrgo )"

// JSONGetter fetches JSON with a cache, a minimum interval between calls and a User-Agent.
type JSONGetter struct {
	Name     string
	HTTP     *http.Client
	Cache    Cache
	Interval time.Duration // minimum time between real calls (MusicBrainz: 1 s)

	mu   sync.Mutex
	last time.Time
}

// Get fetches url into out, caching the body for ttl.
func (g *JSONGetter) Get(ctx context.Context, url string, ttl time.Duration, out any) error {
	key := g.Name + ":" + url
	if g.Cache != nil {
		if b, ok := g.Cache.Get(ctx, key); ok {
			return json.Unmarshal(b, out)
		}
	}
	if g.Interval > 0 {
		g.mu.Lock()
		wait := g.Interval - time.Since(g.last)
		if wait > 0 {
			select {
			case <-ctx.Done():
				g.mu.Unlock()
				return ctx.Err()
			case <-time.After(wait):
			}
		}
		g.last = time.Now()
		g.mu.Unlock()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", UserAgent)
	req.Header.Set("Accept", "application/json")
	hc := g.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 30 * time.Second}
	}
	resp, err := hc.Do(req)
	if err != nil {
		return fmt.Errorf("%s: %w", g.Name, err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return err
	}
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return fmt.Errorf("%s: %w", g.Name, core.ErrNotFound)
	case resp.StatusCode == http.StatusServiceUnavailable || resp.StatusCode == http.StatusTooManyRequests:
		after, _ := strconv.Atoi(resp.Header.Get("Retry-After"))
		return &core.RetryAfterError{After: time.Duration(max(after, 1)) * time.Second, Err: fmt.Errorf("%s: rate limited", g.Name)}
	case resp.StatusCode >= 400:
		return fmt.Errorf("%s: HTTP %d", g.Name, resp.StatusCode)
	}
	if err := json.Unmarshal(b, out); err != nil {
		return fmt.Errorf("%s: %w", g.Name, err)
	}
	if g.Cache != nil {
		_ = g.Cache.Put(ctx, key, b, ttl)
	}
	return nil
}
