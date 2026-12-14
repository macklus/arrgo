package app

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/metadata"
	"github.com/macklus/arrgo/internal/metadata/trakt"
	"github.com/macklus/arrgo/internal/web/views"
)

// Live providers are asked over the internet without a local catalog. Their state and keys
// are settings: provider.<name>.enabled and provider.<name>.<field>.
const settingLivePrefix = "provider."

// liveDef is a live provider: its description and how to build it. A provider either finds
// titles (search), enriches what others find (enrich), or feeds import lists (Trakt, wired
// apart in New).
type liveDef struct {
	Info   metadata.Info
	Group  string // heading in Settings → Providers (views.LiveGroupOrder)
	search func(cache metadata.Cache, cred metadata.Creds) core.MetadataProvider
	enrich func(cache metadata.Cache, cred metadata.Creds) core.Enricher
}

func liveKey(prov, field string) string { return settingLivePrefix + prov + "." + field }

func liveDefOf(prov string) (liveDef, bool) {
	for _, d := range liveDefs {
		if d.Info.Name == prov {
			return d, true
		}
	}
	return liveDef{}, false
}

// liveCreds reads a live provider's fields from the settings.
func (a *App) liveCreds(prov string) metadata.Creds {
	return func(field string) string { return a.Repo.Setting(context.Background(), liveKey(prov, field), "") }
}

// liveOn reports a live provider switched on with every required field set.
func (a *App) liveOn(d liveDef) func() bool {
	cred := a.liveCreds(d.Info.Name)
	return func() bool {
		return a.Repo.Setting(context.Background(), liveKey(d.Info.Name, "enabled"), "") == "true" && d.Info.Missing(cred) == ""
	}
}

// liveProviders builds the search providers and enrichers, each behind a gate that follows
// its settings, so connecting or disconnecting one needs no restart.
func (a *App) liveProviders() (search []core.MetadataProvider, enrich []core.Enricher) {
	for _, d := range liveDefs {
		cred := a.liveCreds(d.Info.Name)
		if d.search != nil {
			search = append(search, metadata.Gate{MetadataProvider: d.search(a.Cache, cred), On: a.liveOn(d)})
		}
		if d.enrich != nil {
			enrich = append(enrich, metadata.EnrichGate{Enricher: d.enrich(a.Cache, cred), On: a.liveOn(d)})
		}
	}
	return search, enrich
}

// liveInfo is the state of the live providers for Settings → Providers.
func (a *App) liveInfo(ctx context.Context) []views.LiveProvider {
	var out []views.LiveProvider
	for _, d := range liveDefs {
		cred := a.liveCreds(d.Info.Name)
		var kinds []string
		for _, k := range d.Info.Kinds {
			kinds = append(kinds, string(k))
		}
		l := views.LiveProvider{Name: d.Info.Name, Label: d.Info.Label, Kinds: strings.Join(kinds, ", "), About: d.Info.About,
			SignupURL: d.Info.SignupURL, Terms: d.Info.Terms, Group: d.Group, Role: d.Info.Role,
			Enabled: a.Repo.Setting(ctx, liveKey(d.Info.Name, "enabled"), "") == "true", Missing: d.Info.Missing(cred)}
		for _, f := range d.Info.Fields {
			v := cred(f.Name)
			lf := views.LiveField{Name: f.Name, Label: f.Label, Help: f.Help, Secret: f.Secret, Required: f.Required, Set: v != ""}
			if !f.Secret {
				lf.Value = v
			}
			l.Fields = append(l.Fields, lf)
		}
		out = append(out, l)
	}
	return out
}

// SaveLive switches a live provider on or off and stores the given fields ("" removes one).
func (a *App) SaveLive(ctx context.Context, prov string, enabled bool, fields map[string]string) error {
	d, ok := liveDefOf(prov)
	if !ok {
		return fmt.Errorf("unknown provider %q", prov)
	}
	for _, f := range d.Info.Fields {
		if v, ok := fields[f.Name]; ok {
			if err := a.Repo.SetSetting(ctx, liveKey(prov, f.Name), strings.TrimSpace(v)); err != nil {
				return err
			}
		}
	}
	return a.Repo.SetSetting(ctx, liveKey(prov, "enabled"), strconv.FormatBool(enabled))
}

// traktGate serves Trakt import lists only while Trakt is connected.
type traktGate struct {
	c  *trakt.Client
	on func() bool
}

var errTraktOff = errors.New("trakt is not connected (Settings → Providers → Metadata providers)")

func (g traktGate) List(ctx context.Context, user, slug string) ([]core.Entity, error) {
	if !g.on() {
		return nil, errTraktOff
	}
	return g.c.List(ctx, user, slug)
}

func (g traktGate) Watchlist(ctx context.Context, user string) ([]core.Entity, error) {
	if !g.on() {
		return nil, errTraktOff
	}
	return g.c.Watchlist(ctx, user)
}

func (g traktGate) Popular(ctx context.Context, k core.MediaKind, limit int) ([]core.Entity, error) {
	if !g.on() {
		return nil, errTraktOff
	}
	return g.c.Popular(ctx, k, limit)
}

func (g traktGate) Trending(ctx context.Context, k core.MediaKind, limit int) ([]core.Entity, error) {
	if !g.on() {
		return nil, errTraktOff
	}
	return g.c.Trending(ctx, k, limit)
}

func (a *App) traktLists() traktGate {
	d, _ := liveDefOf(trakt.Info.Name)
	return traktGate{c: trakt.New("", a.Cache, a.liveCreds(d.Info.Name)), on: a.liveOn(d)}
}
