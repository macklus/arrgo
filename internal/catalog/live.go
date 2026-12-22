package catalog

import (
	"context"
	"errors"

	"github.com/macklus/arrgo/internal/core"
)

// Roles of a live provider in Settings → Metadata providers.
const (
	RoleSearch = "search" // finds titles and gives their details (core.MetadataProvider)
	RoleEnrich = "enrich" // adds artwork, ratings, genres or ids (core.Enricher)
	RoleLists  = "lists"  // import lists
)

// Field is a credential or option a live provider asks for in its panel.
type Field struct {
	Name     string // settings key: provider.<provider>.<name>
	Label    string
	Help     string
	Secret   bool // shown as a password field
	Required bool // the provider is not usable without it
}

// Info describes a live provider for Settings → Metadata providers.
type Info struct {
	Name      string // also the id key of search providers (Entity.IDs[Name])
	Label     string
	Kinds     []core.MediaKind
	Role      string
	About     string // what it adds, one or two sentences
	SignupURL string // where to get the key ("" = none needed)
	Terms     string // limits or conditions worth knowing (rate limits, non-commercial use)
	Fields    []Field
}

// Creds reads a field of the provider's settings ("" when not set).
type Creds func(field string) string

// Missing reports the first required field without a value ("" = none).
func (i Info) Missing(cred Creds) string {
	for _, f := range i.Fields {
		if f.Required && cred(f.Name) == "" {
			return f.Label
		}
	}
	return ""
}

// Gate switches a search provider on and off without rebuilding the chain: while off it
// answers ErrNotConfigured, which the chain skips. Report, when set, hears the outcome of
// each call (nil on success; "not found" and "not configured" are not reported).
type Gate struct {
	core.MetadataProvider
	On     func() bool
	Report func(err error)
}

func report(r func(error), err error) {
	if r == nil || errors.Is(err, ErrNotConfigured) || errors.Is(err, core.ErrNotFound) {
		return
	}
	r(err)
}

func (g Gate) Lookup(ctx context.Context, q core.Query) ([]core.Entity, error) {
	if !g.On() {
		return nil, ErrNotConfigured
	}
	res, err := g.MetadataProvider.Lookup(ctx, q)
	report(g.Report, err)
	return res, err
}

func (g Gate) Get(ctx context.Context, k core.MediaKind, id string) (*core.Entity, error) {
	if !g.On() {
		return nil, ErrNotConfigured
	}
	e, err := g.MetadataProvider.Get(ctx, k, id)
	report(g.Report, err)
	return e, err
}

// IDKey forwards the wrapped provider's id key.
func (g Gate) IDKey() string {
	if ik, ok := g.MetadataProvider.(core.IDKeyer); ok {
		return ik.IDKey()
	}
	return ""
}

// EnrichGate is Gate for enrichers.
type EnrichGate struct {
	core.Enricher
	On     func() bool
	Report func(err error)
}

func (g EnrichGate) Enrich(ctx context.Context, e *core.Entity) error {
	if !g.On() {
		return nil
	}
	err := g.Enricher.Enrich(ctx, e)
	report(g.Report, err)
	return err
}

// WithLocal is a live provider with a local copy of its catalogue: searches are answered
// by the copy once it is ready (no API call), details and episodes by the live API, falling
// back to the copy when the API fails.
type WithLocal struct {
	core.MetadataProvider // the live API
	Local                 core.MetadataProvider
	Ready                 func() bool
}

func (w WithLocal) Lookup(ctx context.Context, q core.Query) ([]core.Entity, error) {
	if w.Ready() {
		if res, err := w.Local.Lookup(ctx, q); err == nil && len(res) > 0 {
			return res, nil
		}
	}
	return w.MetadataProvider.Lookup(ctx, q)
}

func (w WithLocal) Get(ctx context.Context, k core.MediaKind, id string) (*core.Entity, error) {
	e, err := w.MetadataProvider.Get(ctx, k, id)
	if err != nil && w.Ready() {
		if le, lerr := w.Local.Get(ctx, k, id); lerr == nil {
			return le, nil
		}
	}
	return e, err
}

// IDKey forwards the live provider's id key.
func (w WithLocal) IDKey() string {
	if ik, ok := w.MetadataProvider.(core.IDKeyer); ok {
		return ik.IDKey()
	}
	return ""
}

// Keyed gives a provider whose ids are not unique on their own (a local catalog keyed
// "snes:super-mario-world") an id key, so the chain routes "<key>:<id>" to it only, and
// applies Query.Platform to its game results.
type Keyed struct {
	core.MetadataProvider
	Key string
}

func (k Keyed) IDKey() string { return k.Key }

func (k Keyed) Lookup(ctx context.Context, q core.Query) ([]core.Entity, error) {
	res, err := k.MetadataProvider.Lookup(ctx, q)
	if err != nil || q.Platform == "" {
		return res, err
	}
	out := res[:0]
	for _, e := range res {
		if pl := e.Extra["platform"]; pl == "" || pl == q.Platform {
			out = append(out, e)
		}
	}
	return out, nil
}
