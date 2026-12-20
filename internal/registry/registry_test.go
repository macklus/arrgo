package registry

import (
	"slices"
	"testing"

	"github.com/macklus/arrgo/internal/store"
)

func TestEveryPluginHasAFormAndABuilder(t *testing.T) {
	r := &Registry{}
	factories := r.SourceFactories()
	for _, s := range Sources {
		spec, ok := SpecFor(store.TableSources, s.Name)
		if !ok {
			t.Errorf("source %s has no form", s.Name)
			continue
		}
		if factories[s.Name] == nil {
			t.Errorf("source %s has no builder", s.Name)
		}
		var kinds []string
		for _, f := range spec.Fields {
			if f.Key == "kind" {
				kinds = f.Options
			}
		}
		if !slices.Contains(kinds, "game") {
			t.Errorf("source %s cannot be forced to games: %v", s.Name, kinds)
		}
	}
	for _, d := range Downloads {
		if _, ok := SpecFor(store.TableClients, d.Name); ok == d.Builtin {
			t.Errorf("download module %s: form %v, built-in %v", d.Name, ok, d.Builtin)
		}
	}
}
