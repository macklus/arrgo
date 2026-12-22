package catalog

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/macklus/arrgo/internal/kit/fetch"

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
	// Auth, when set, adds credentials to each request (headers or query). It is not part of
	// the cache key, so answers are shared between keys.
	Auth func(r *http.Request)
	// Check, when set, inspects a 200 answer: APIs that report errors in the body (GraphQL
	// "errors", {"error": ...}) return them here, and such answers are not cached.
	Check func(body []byte) error

	mu   sync.Mutex
	last time.Time
}

// Get fetches url into out, caching the body for ttl.
func (g *JSONGetter) Get(ctx context.Context, url string, ttl time.Duration, out any) error {
	b, err := g.GetRaw(ctx, url, "application/json", ttl)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, out); err != nil {
		return fmt.Errorf("%s: %w", g.Name, err)
	}
	return nil
}

// GetRaw fetches url and returns its body (XML, gzip, text...), caching it for ttl.
func (g *JSONGetter) GetRaw(ctx context.Context, url, accept string, ttl time.Duration) ([]byte, error) {
	return g.do(ctx, http.MethodGet, url, nil, accept, ttl)
}

// Post sends body as JSON (GraphQL APIs) and decodes the answer into out, caching it for ttl
// under the URL and the body.
func (g *JSONGetter) Post(ctx context.Context, url string, body any, ttl time.Duration, out any) error {
	in, err := json.Marshal(body)
	if err != nil {
		return err
	}
	b, err := g.do(ctx, http.MethodPost, url, in, "application/json", ttl)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, out); err != nil {
		return fmt.Errorf("%s: %w", g.Name, err)
	}
	return nil
}

func (g *JSONGetter) do(ctx context.Context, method, url string, body []byte, accept string, ttl time.Duration) ([]byte, error) {
	key := g.Name + ":" + url
	if body != nil {
		key += "\n" + string(body)
	}
	if g.Cache != nil {
		if b, ok := g.Cache.Get(ctx, key); ok {
			return b, nil
		}
	}
	if g.Interval > 0 {
		g.mu.Lock()
		wait := g.Interval - time.Since(g.last)
		if wait > 0 {
			select {
			case <-ctx.Done():
				g.mu.Unlock()
				return nil, ctx.Err()
			case <-time.After(wait):
			}
		}
		g.last = time.Now()
		g.mu.Unlock()
	}
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, rd)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", UserAgent)
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if g.Auth != nil {
		g.Auth(req)
	}
	hc := g.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 30 * time.Second}
	}
	resp, err := hc.Do(req)
	err = fetch.RedactErr(err)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", g.Name, err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return nil, err
	}
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return nil, fmt.Errorf("%s: %w", g.Name, core.ErrNotFound)
	case resp.StatusCode == http.StatusServiceUnavailable || resp.StatusCode == http.StatusTooManyRequests:
		return nil, &core.RetryAfterError{After: core.RetryAfter(resp.Header.Get("Retry-After"), time.Second), Err: fmt.Errorf("%s: rate limited", g.Name)}
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return nil, fmt.Errorf("%s: HTTP %d (check the key in Settings → Metadata providers)", g.Name, resp.StatusCode)
	case resp.StatusCode >= 400:
		return nil, fmt.Errorf("%s: HTTP %d", g.Name, resp.StatusCode)
	}
	if g.Check != nil {
		if err := g.Check(b); err != nil {
			return nil, err
		}
	}
	if g.Cache != nil {
		_ = g.Cache.Put(ctx, key, b, ttl)
	}
	return b, nil
}
