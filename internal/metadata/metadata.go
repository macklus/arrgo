// Package metadata resolves entities through a chain of providers: local metadata pack
// databases first, then live APIs (which cache their answers in cache.db).
package metadata

import (
	"context"
	"errors"
	"time"

	"github.com/macklus/arrgo/internal/core"
)

// Cache stores raw API answers (cache.db).
type Cache interface {
	Get(ctx context.Context, key string) ([]byte, bool)
	Put(ctx context.Context, key string, body []byte, ttl time.Duration) error
}

// ErrNotConfigured is returned by providers that lack credentials.
var ErrNotConfigured = errors.New("metadata provider not configured")

// Chain tries providers in order for each kind: the first that answers wins.
type Chain struct {
	Providers []core.MetadataProvider
}

func (c *Chain) forKind(k core.MediaKind) []core.MetadataProvider {
	var out []core.MetadataProvider
	for _, p := range c.Providers {
		for _, pk := range p.Kinds() {
			if pk == k {
				out = append(out, p)
				break
			}
		}
	}
	return out
}

// Available reports whether some provider serves the kind.
func (c *Chain) Available(k core.MediaKind) bool { return len(c.forKind(k)) > 0 }

// Lookup searches with the first provider that returns results.
func (c *Chain) Lookup(ctx context.Context, q core.Query) ([]core.Entity, error) {
	var last error = ErrNotConfigured
	for _, p := range c.forKind(q.Kind) {
		res, err := p.Lookup(ctx, q)
		if err == nil && len(res) > 0 {
			return res, nil
		}
		if err != nil {
			last = err
		} else {
			last = nil
		}
	}
	return nil, last
}

// Get resolves one entity by provider id with the first provider that knows it.
func (c *Chain) Get(ctx context.Context, kind core.MediaKind, id string) (*core.Entity, error) {
	var last error = ErrNotConfigured
	for _, p := range c.forKind(kind) {
		e, err := p.Get(ctx, kind, id)
		if err == nil && e != nil {
			return e, nil
		}
		last = err
	}
	return nil, last
}
