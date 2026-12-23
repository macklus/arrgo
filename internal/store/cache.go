package store

import (
	"context"
	"time"

	"github.com/macklus/arrgo/internal/core"
)

// Cache is the repository over cache.db (disposable).
type Cache struct{ *DB }

// Get returns a cached body that has not expired.
func (c Cache) Get(ctx context.Context, key string) ([]byte, bool) {
	if core.IsFresh(ctx) {
		return nil, false
	}
	var b []byte
	err := c.R.QueryRowContext(ctx, `SELECT body FROM http_cache WHERE key = ? AND expires_at > unixepoch()`, key).Scan(&b)
	return b, err == nil
}

// Put stores a body for ttl.
func (c Cache) Put(ctx context.Context, key string, body []byte, ttl time.Duration) error {
	_, err := c.W.ExecContext(ctx, `INSERT INTO http_cache(key, body, expires_at) VALUES (?, ?, ?)
		ON CONFLICT(key) DO UPDATE SET body = excluded.body, expires_at = excluded.expires_at`,
		key, body, time.Now().Add(ttl).Unix())
	return err
}

// Purge deletes expired entries.
func (c Cache) Purge(ctx context.Context) error {
	_, err := c.W.ExecContext(ctx, `DELETE FROM http_cache WHERE expires_at <= unixepoch()`)
	return err
}

// FetchSession is what worked last time for a domain (fetch tier, cookies, user agent).
type FetchSession struct {
	Domain    string
	Tier      int
	Cookies   string // JSON list of name/value
	UserAgent string
	ExpiresAt time.Time
}

// FetchSession returns the stored session for a domain.
func (c Cache) FetchSession(ctx context.Context, domain string) (FetchSession, bool) {
	s := FetchSession{Domain: domain}
	var exp int64
	err := c.R.QueryRowContext(ctx, `SELECT tier, coalesce(cookies_json, ''), coalesce(user_agent, ''), coalesce(expires_at, 0)
		FROM fetch_sessions WHERE domain = ?`, domain).Scan(&s.Tier, &s.Cookies, &s.UserAgent, &exp)
	if err != nil {
		return s, false
	}
	s.ExpiresAt = time.Unix(exp, 0)
	if exp > 0 && time.Now().After(s.ExpiresAt) {
		return s, false
	}
	return s, true
}

// SaveFetchSession stores what worked for a domain.
func (c Cache) SaveFetchSession(ctx context.Context, s FetchSession) error {
	_, err := c.W.ExecContext(ctx, `INSERT INTO fetch_sessions(domain, tier, cookies_json, user_agent, expires_at) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(domain) DO UPDATE SET tier = excluded.tier, cookies_json = excluded.cookies_json,
			user_agent = excluded.user_agent, expires_at = excluded.expires_at`,
		s.Domain, s.Tier, s.Cookies, s.UserAgent, s.ExpiresAt.Unix())
	return err
}
