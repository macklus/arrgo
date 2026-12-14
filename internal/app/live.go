package app

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/metadata"
	"github.com/macklus/arrgo/internal/web/views"
)

// Live providers are asked over the internet. Their state and keys are settings:
// provider.<name>.enabled and provider.<name>.<field>. Providers that need no key are on
// until an admin disconnects them. TVmaze and AniList also keep a local copy of their
// catalogue (a catalogDef with Live set), shown in their panel.
const settingLivePrefix = "provider."

// liveDef is a live provider: its description and how to build it. A provider either finds
// titles (search) or enriches what others find (enrich).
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

// liveErrors keeps the last error of each live provider (in memory: cleared by a success
// or a restart).
type liveErrors struct {
	mu  sync.Mutex
	err map[string]liveErr
}

type liveErr struct {
	msg string
	at  time.Time
}

func (l *liveErrors) set(prov string, err error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.err == nil {
		l.err = map[string]liveErr{}
	}
	if err == nil {
		delete(l.err, prov)
		return
	}
	l.err[prov] = liveErr{msg: err.Error(), at: time.Now()}
}

func (l *liveErrors) get(prov string) (liveErr, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	e, ok := l.err[prov]
	return e, ok
}

// liveCreds reads a live provider's fields from the settings.
func (a *App) liveCreds(prov string) metadata.Creds {
	return func(field string) string { return a.Repo.Setting(context.Background(), liveKey(prov, field), "") }
}

// liveEnabled reports whether a live provider is switched on: as set by an admin, else on
// when it needs no key and catalog.live_providers is on.
func (a *App) liveEnabled(ctx context.Context, d liveDef) bool {
	def := "false"
	if a.Cfg.Catalog.LiveProviders && d.Info.Missing(func(string) string { return "" }) == "" {
		def = "true"
	}
	return a.Repo.Setting(ctx, liveKey(d.Info.Name, "enabled"), def) == "true"
}

// liveOn reports a live provider switched on with every required field set.
func (a *App) liveOn(d liveDef) func() bool {
	cred := a.liveCreds(d.Info.Name)
	return func() bool { return a.liveEnabled(context.Background(), d) && d.Info.Missing(cred) == "" }
}

// liveProviders builds the search providers and enrichers, each behind a gate that follows
// its settings (connecting or disconnecting needs no restart) and records its last error.
// A provider with a local copy answers searches from it once it is indexed.
func (a *App) liveProviders() (search []core.MetadataProvider, enrich []core.Enricher) {
	for _, d := range liveDefs {
		name := d.Info.Name
		cred := a.liveCreds(name)
		rep := func(err error) { a.liveErrs.set(name, err) }
		if d.search != nil {
			p := d.search(a.Cache, cred)
			if db := a.MetaDBs[name]; db != nil {
				p = metadata.WithLocal{MetadataProvider: p, Local: db, Ready: func() bool {
					return a.CatalogEnabled(name) && db.State(context.Background(), "last_sync") != ""
				}}
			}
			search = append(search, metadata.Gate{MetadataProvider: p, On: a.liveOn(d), Report: rep})
		}
		if d.enrich != nil {
			enrich = append(enrich, metadata.EnrichGate{Enricher: d.enrich(a.Cache, cred), On: a.liveOn(d), Report: rep})
		}
	}
	return search, enrich
}

// liveInfo is the state of the live providers for Settings → Providers; catalogs are the
// local catalogs already described (the local copies are among them).
func (a *App) liveInfo(ctx context.Context, catalogs []views.Catalog) []views.LiveProvider {
	var out []views.LiveProvider
	for _, d := range liveDefs {
		cred := a.liveCreds(d.Info.Name)
		var kinds []string
		for _, k := range d.Info.Kinds {
			kinds = append(kinds, string(k))
		}
		l := views.LiveProvider{Name: d.Info.Name, Label: d.Info.Label, Kinds: strings.Join(kinds, ", "), About: d.Info.About,
			SignupURL: d.Info.SignupURL, Terms: d.Info.Terms, Group: d.Group, Role: d.Info.Role,
			Enabled: a.liveEnabled(ctx, d), Missing: d.Info.Missing(cred)}
		if e, ok := a.liveErrs.get(d.Info.Name); ok {
			l.Error, l.ErrorAt = e.msg, e.at
		}
		for _, f := range d.Info.Fields {
			v := cred(f.Name)
			lf := views.LiveField{Name: f.Name, Label: f.Label, Help: f.Help, Secret: f.Secret, Required: f.Required, Set: v != ""}
			if !f.Secret {
				lf.Value = v
			}
			l.Fields = append(l.Fields, lf)
		}
		for i := range catalogs {
			if catalogs[i].Provider == d.Info.Name && catalogs[i].Live {
				c := catalogs[i]
				l.Catalog = &c
			}
		}
		out = append(out, l)
	}
	return out
}

// SaveLive switches a live provider on or off and stores the given fields ("" removes one).
// Switching on a provider with a local copy that was never indexed starts its indexing.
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
	if err := a.Repo.SetSetting(ctx, liveKey(prov, "enabled"), strconv.FormatBool(enabled)); err != nil {
		return err
	}
	if !enabled {
		a.liveErrs.set(prov, nil)
	}
	a.startLiveCopy(ctx, prov)
	return nil
}

// startLiveCopy starts the first indexing of a keyless local copy (TVmaze, AniList, Retro
// games) when it is on and was never indexed. Unlike the big catalogs, one that failed (a
// provider's rate limit, a network cut) is tried again: at every start-up and on Connect.
func (a *App) startLiveCopy(ctx context.Context, prov string) {
	def, ok := catalogDefOf(prov)
	db := a.MetaDBs[prov]
	if !ok || !def.Live && !def.Default || db == nil || !a.CatalogEnabled(prov) || db.State(ctx, "last_sync") != "" {
		return
	}
	if err := a.StartCatalog(prov); err == nil {
		a.Log.Info("local copy indexing started", "provider", prov)
	}
}
