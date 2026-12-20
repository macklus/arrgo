// Package metadata resolves entities through a chain of providers: local metadata pack
// databases first, then live APIs (which cache their answers in cache.db). Enrichers add
// artwork, ratings, genres and ids to what the chain returns.
package catalog

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/macklus/arrgo/internal/core"
)

// Cache stores raw API answers (cache.db).
type Cache interface {
	Get(ctx context.Context, key string) ([]byte, bool)
	Put(ctx context.Context, key string, body []byte, ttl time.Duration) error
}

// ErrNotConfigured is returned by providers that lack credentials or are switched off.
var ErrNotConfigured = errors.New("metadata provider not configured")

// Chain tries providers in order for each kind: the first that answers wins.
type Chain struct {
	Providers []core.MetadataProvider
	Enrichers []core.Enricher
}

func hasKind(kinds []core.MediaKind, k core.MediaKind) bool {
	for _, pk := range kinds {
		if pk == k {
			return true
		}
	}
	return false
}

func (c *Chain) forKind(k core.MediaKind) []core.MetadataProvider {
	var out []core.MetadataProvider
	for _, p := range c.Providers {
		if hasKind(p.Kinds(), k) {
			out = append(out, p)
		}
	}
	return out
}

// keyed returns the provider whose ids live under key, if any.
func (c *Chain) keyed(k core.MediaKind, key string) core.MetadataProvider {
	for _, p := range c.forKind(k) {
		if ik, ok := p.(core.IDKeyer); ok && ik.IDKey() == key {
			return p
		}
	}
	return nil
}

// Keyed reports whether some provider of the kind keeps its ids under key: the add forms
// then pass "<key>:<id>" to Get instead of the bare id.
func (c *Chain) Keyed(k core.MediaKind, key string) bool { return c.keyed(k, key) != nil }

// Available reports whether some provider serves the kind.
func (c *Chain) Available(k core.MediaKind) bool { return len(c.forKind(k)) > 0 }

// Lookup searches with the first provider that returns results. "<key>: text" (tvmaze:
// Lost, discogs: Artist - Album) searches only that provider.
func (c *Chain) Lookup(ctx context.Context, q core.Query) ([]core.Entity, error) {
	provs := c.forKind(q.Kind)
	if key, text, ok := strings.Cut(q.Text, ":"); ok && !strings.ContainsAny(key, " \t") {
		if p := c.keyed(q.Kind, strings.ToLower(key)); p != nil {
			provs, q.Text = []core.MetadataProvider{p}, strings.TrimSpace(text)
		}
	}
	if q.Kind == core.KindGame && len(provs) > 1 {
		return c.lookupAll(ctx, q, provs)
	}
	var last error = ErrNotConfigured
	for _, p := range provs {
		res, err := p.Lookup(ctx, q)
		res = ofKind(res, q.Kind)
		if err == nil && len(res) > 0 {
			markKeyed(p, res)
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

// ofKind keeps the results of the kind searched for (results that do not say their kind are
// kept): a provider serving several kinds must not answer a movie search with a book.
func ofKind(res []core.Entity, k core.MediaKind) []core.Entity {
	if k == "" {
		return res
	}
	return slices.DeleteFunc(res, func(e core.Entity) bool { return e.Kind != "" && e.Kind != k })
}

// gameResults is how many results each provider adds to a game search.
const gameResults = 10

// lookupAll asks every provider and puts their results together: game providers cover
// different platforms (a retro catalog, Steam, Wikidata), so the first answer is not the
// whole answer.
func (c *Chain) lookupAll(ctx context.Context, q core.Query, provs []core.MetadataProvider) ([]core.Entity, error) {
	var out []core.Entity
	var last error = ErrNotConfigured
	for _, p := range provs {
		res, err := p.Lookup(ctx, q)
		if err != nil {
			last = err
			continue
		}
		res = ofKind(res, q.Kind)
		if len(res) > gameResults {
			res = res[:gameResults]
		}
		markKeyed(p, res)
		out = append(out, res...)
	}
	if len(out) > 0 {
		return out, nil
	}
	if last == ErrNotConfigured {
		return nil, nil
	}
	return nil, last
}

// markKeyed records in each result of a keyed provider the key to add it by.
func markKeyed(p core.MetadataProvider, res []core.Entity) {
	if ik, ok := p.(core.IDKeyer); ok {
		for i := range res {
			if id := res[i].IDs[ik.IDKey()]; id != "" {
				Fill(&res[i], nil, nil, map[string]string{ExtraLookupKey: ik.IDKey() + ":" + id})
			}
		}
	}
}

// ExtraLookupKey marks a lookup result found by a keyed provider with the key to add it by.
const ExtraLookupKey = "lookup_key"

// Key is the "<provider>:<id>" to add a lookup result by: the keyed provider that found it,
// else its tmdb, mbid, olid or isbn id ("" = none).
func Key(e core.Entity) string {
	if k := e.Extra[ExtraLookupKey]; k != "" {
		return k
	}
	for _, p := range []string{"tmdb", "mbid", "olid", "isbn"} {
		if v := e.IDs[p]; v != "" {
			return p + ":" + v
		}
	}
	return ""
}

// GetID is what to pass to Get for a "<provider>:<id>" key: the bare id for the providers
// arrgo always had (tmdb, imdb, mbid, olid, isbn), the whole key for keyed ones.
func GetID(key string) string {
	prov, id, ok := strings.Cut(key, ":")
	if !ok {
		return key
	}
	switch prov {
	case "tmdb", "imdb", "mbid", "olid", "isbn":
		return id
	}
	return key
}

// Get resolves one entity by provider id with the first provider that knows it, then runs
// the enrichers of its kind. "<key>:<id>" of a keyed provider goes only to it; any other
// prefix (tmdb:, mbid:, olid:, isbn:) is dropped, and those ids never reach keyed providers.
func (c *Chain) Get(ctx context.Context, kind core.MediaKind, id string) (*core.Entity, error) {
	var provs []core.MetadataProvider
	if key, rest, ok := strings.Cut(id, ":"); ok {
		if p := c.keyed(kind, key); p != nil {
			provs = []core.MetadataProvider{p}
		}
		id = rest
	}
	if provs == nil {
		for _, p := range c.forKind(kind) {
			if _, keyed := p.(core.IDKeyer); !keyed {
				provs = append(provs, p)
			}
		}
	}
	var last error = ErrNotConfigured
	for _, p := range provs {
		e, err := p.Get(ctx, kind, id)
		if err == nil && e != nil {
			c.Enrich(ctx, e)
			return e, nil
		}
		last = err
	}
	return nil, last
}

// Enrich runs every enricher of the entity's kind. Their failures are ignored: the entity
// is already resolved and enrichment is best effort.
func (c *Chain) Enrich(ctx context.Context, e *core.Entity) {
	for _, en := range c.Enrichers {
		if hasKind(en.Kinds(), e.Kind) {
			_ = en.Enrich(ctx, e)
		}
	}
}

// Fill sets the entity's id, image and extra values that are still empty: enrichers never
// replace what the resolving provider gave.
func Fill(e *core.Entity, ids, images, extra map[string]string) {
	put := func(dst *map[string]string, src map[string]string) {
		for k, v := range src {
			if v == "" {
				continue
			}
			if *dst == nil {
				*dst = map[string]string{}
			}
			if (*dst)[k] == "" {
				(*dst)[k] = v
			}
		}
	}
	put(&e.IDs, ids)
	put(&e.ImageRefs, images)
	put(&e.Extra, extra)
}
