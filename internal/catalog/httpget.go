package catalog

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/macklus/arrgo/internal/kit/fetch"

	"github.com/macklus/arrgo/internal/core"
)

// UserAgent identifies arrgo to public metadata APIs (MusicBrainz requires one). It carries
// no personal data.
const UserAgent = "arrgo/1 ( https://github.com/macklus/arrgo )"

// Below is the interval between calls that keeps 10% below a provider's limit of perSecond
// requests a second (the margin arrgo keeps under every published limit).
func Below(perSecond float64) time.Duration {
	return time.Duration(float64(time.Second) / (perSecond * 0.9))
}

// JSONGetter fetches JSON with a cache, a minimum interval between calls and a User-Agent.
// Calls may run at the same time; their starts are spaced by Interval. A "rate limited"
// answer pauses every call of the getter for the time the provider asks.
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
	// PerMinute names a response header with the provider's current limit a minute (AniList's
	// X-RateLimit-Limit: 90, or 30 while it runs degraded): Interval follows it, 10% below.
	PerMinute string

	mu     sync.Mutex
	last   time.Time
	paused time.Time // no call before this (the provider said "too many requests")
}

// CurrentInterval is the spacing in use (it follows PerMinute when set).
func (g *JSONGetter) CurrentInterval() time.Duration {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.Interval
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
	// One call at a time goes through here: it waits for a pause the provider asked for,
	// then for the spacing since the previous call; the request itself runs unlocked.
	g.mu.Lock()
	wait := time.Until(g.paused)
	if g.Interval > 0 {
		wait = max(wait, g.Interval-time.Since(g.last))
	}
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
	if g.PerMinute != "" {
		if n, err := strconv.Atoi(resp.Header.Get(g.PerMinute)); err == nil && n > 0 {
			g.mu.Lock()
			g.Interval = Below(float64(n) / 60)
			g.mu.Unlock()
		}
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return nil, err
	}
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return nil, fmt.Errorf("%s: %w", g.Name, core.ErrNotFound)
	case resp.StatusCode == http.StatusServiceUnavailable || resp.StatusCode == http.StatusTooManyRequests:
		after := core.RetryAfter(resp.Header.Get("Retry-After"), time.Second)
		g.mu.Lock()
		if until := time.Now().Add(after); until.After(g.paused) {
			g.paused = until
		}
		g.mu.Unlock()
		return nil, &core.RetryAfterError{After: after, Err: fmt.Errorf("%s: rate limited", g.Name)}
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
