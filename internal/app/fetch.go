package app

import (
	"context"
	"encoding/json"

	"github.com/macklus/arrgo/internal/kit/fetch"
	"github.com/macklus/arrgo/internal/store"
)

// fetchSessions stores solved challenge sessions in cache.db (fetch_sessions).
type fetchSessions struct{ c store.Cache }

func (f fetchSessions) Load(ctx context.Context, domain string) (fetch.Session, bool) {
	s, ok := f.c.FetchSession(ctx, domain)
	if !ok {
		return fetch.Session{}, false
	}
	out := fetch.Session{UserAgent: s.UserAgent, Expires: s.ExpiresAt}
	_ = json.Unmarshal([]byte(s.Cookies), &out.Cookies)
	return out, true
}

func (f fetchSessions) Save(ctx context.Context, domain string, s fetch.Session) error {
	b, _ := json.Marshal(s.Cookies)
	return f.c.SaveFetchSession(ctx, store.FetchSession{Domain: domain, Tier: 2, Cookies: string(b), UserAgent: s.UserAgent, ExpiresAt: s.Expires})
}
