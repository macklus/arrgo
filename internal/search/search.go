// Package search answers the question behind arrgo's search box: for a title found in the
// content databases, is it already in the library, downloading, available in one of the
// sources, or nowhere yet?
package search

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/media"
	"github.com/macklus/arrgo/internal/store"
)

// State of a title for the user.
type State string

const (
	Have        State = "have"        // in the library with its file(s)
	Downloading State = "downloading" // a download or its processing is running
	Wanted      State = "wanted"      // in the library, monitored, waiting for a release
	Available   State = "available"   // not in the library, but the sources have releases
	Missing     State = "missing"     // not in the library and no source has it yet
)

// Availability is what the sources' index holds for a title.
type Availability struct {
	Releases int    // matching releases
	Sources  int    // distinct sources offering them
	Best     string // best quality among them ("" when unknown)
}

// Finder looks titles up in the provider database (index.db).
type Finder struct {
	Index store.Index
	Kinds media.Registry
}

// Available counts the releases of a title, whether it is in the library or not: releases
// identified as it by its provider ids (whatever title they carry) and releases under its
// titles that the kind's matching accepts.
func (f Finder) Available(ctx context.Context, e core.Entity) Availability {
	h, err := f.Kinds.Get(e.Kind)
	if err != nil {
		return Availability{}
	}
	titles := h.Titles(e, nil)
	items, _ := f.Index.ByTitles(ctx, e.Kind, titles, 0)
	byID, _ := f.Index.ByIdents(ctx, e.Kind, e.IDs)
	seen := map[string]bool{}
	sources := map[int64]bool{}
	var a Availability
	scale := h.Scale()
	rank := func(q string) int {
		return slices.IndexFunc(scale, func(s string) bool { return strings.EqualFold(s, q) })
	}
	add := func(it store.IndexedItem) {
		key := strconv.FormatInt(it.SourceID, 10) + "|" + it.GUID
		if seen[key] {
			return
		}
		seen[key] = true
		a.Releases++
		sources[it.SourceID] = true
		if rank(it.Parsed.Quality) > rank(a.Best) {
			a.Best = it.Parsed.Quality
		}
	}
	for _, it := range items {
		// A series has no single release to match (its episodes do): any release under its
		// titles counts. The other kinds use their own matching (year, artist, platform...).
		if e.Kind == core.KindTV || h.Match(e, nil, it.Parsed) {
			add(it)
		}
	}
	for _, it := range byID {
		add(it)
	}
	a.Sources = len(sources)
	return a
}

// InLibrary returns the library item that has one of e's provider ids.
func InLibrary(ctx context.Context, app store.App, e core.Entity) (core.Entity, bool) {
	for prov, id := range e.IDs {
		if id == "" {
			continue
		}
		if got, err := app.EntityByProviderID(ctx, e.Kind, prov, id); err == nil {
			return got, true
		}
	}
	return core.Entity{}, false
}
