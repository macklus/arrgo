// Package identify tells what each indexed release and each library item is, in the metadata
// providers' terms: its kind, its title and year, and its provider ids (tmdb, imdb, mbid,
// olid, tvmaze, anilist, libretro...).
//
// Releases are grouped by subject (store.Subject: kind, title, year, artist or author,
// platform), so the thousands of releases of one series cost one lookup. Every subject is
// looked up in the local catalogs first (no API calls); the ones they do not know go to the
// live provider APIs, a few per minute. Titles not found are tried again after a while,
// because the catalogs grow. Library items without provider ids (found on disk when no
// provider knew them) are identified the same way and get their ids, artwork and episodes.
package identify

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/macklus/arrgo/internal/catalog"
	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/kit/load"
	"github.com/macklus/arrgo/internal/kit/schedule"
	"github.com/macklus/arrgo/internal/kit/textnorm"
	"github.com/macklus/arrgo/internal/media"
	"github.com/macklus/arrgo/internal/store"
)

// Where an identification came from (store.Ident.Via).
const (
	ViaLocal = "local"
	ViaLive  = "live"
)

// ExtraChecked is the entity extra that holds when the identification of a library item
// without provider ids was last tried (unix seconds).
const ExtraChecked = "ident_checked"

// Details resolves one entity by "<provider>:<id>" (catalog.Chain): what a library item
// gets once identified.
type Details interface {
	Get(ctx context.Context, kind core.MediaKind, id string) (*core.Entity, error)
}

// Identifier runs the identification in the background.
type Identifier struct {
	Index store.Index
	App   store.App
	// Local are the local catalogs (meta-*.db): asked about every title.
	Local []core.MetadataProvider
	// Live are the provider APIs: asked only about titles the catalogs do not know, at most
	// LivePerMinute() a minute (nil or 0 = never).
	Live          []core.MetadataProvider
	LivePerMinute func() int
	// Language is the library language (nil or "" = none): the providers that can are asked
	// for the titles in it too, so a release named in it is recognised.
	Language func() string
	// Guard pauses the passes while the machine is busy (nil = never).
	Guard *load.Guard
	// Details completes identified library items (nil = they keep what the lookup gave).
	Details Details
	// RetryAfter is how long a title not found waits before it is tried again (default 7 days).
	RetryAfter time.Duration
	// Batch is how many titles a pass looks up in the catalogs (default 500).
	Batch int
	// Identified hears the titles each pass identified (to search the library items they
	// are releases of).
	Identified func(ctx context.Context, ids []store.Ident)
	Log        *slog.Logger
	Now        func() time.Time

	wake chan struct{}

	mu          sync.Mutex
	window      time.Time // start of the current minute of live lookups
	liveUsed    int
	lastLibrary time.Time
	lastExpire  time.Time
	running     bool
	last        Report
}

// Report is what the last pass did.
type Report struct {
	At       time.Time
	Local    int // titles looked up in the catalogs
	Live     int // titles looked up live
	Matched  int // of them, identified
	Library  int // library items identified
	LastErr  string
	Duration time.Duration
}

func (x *Identifier) now() time.Time {
	if x.Now != nil {
		return x.Now()
	}
	return time.Now()
}

func (x *Identifier) batch() int {
	if x.Batch > 0 {
		return x.Batch
	}
	return 500
}

func (x *Identifier) retryAfter() time.Duration {
	if x.RetryAfter > 0 {
		return x.RetryAfter
	}
	return 7 * 24 * time.Hour
}

func (x *Identifier) log() *slog.Logger {
	if x.Log != nil {
		return x.Log
	}
	return slog.Default()
}

// Wake asks for a pass now (new items were indexed).
func (x *Identifier) Wake() {
	x.mu.Lock()
	if x.wake == nil {
		x.wake = make(chan struct{}, 1)
	}
	w := x.wake
	x.mu.Unlock()
	select {
	case w <- struct{}{}:
	default:
	}
}

// WakeLibrary asks for a pass that also looks at the library (after a scan).
func (x *Identifier) WakeLibrary() {
	x.mu.Lock()
	x.lastLibrary = time.Time{}
	x.mu.Unlock()
	x.Wake()
}

// Last returns the report of the last pass.
func (x *Identifier) Last() Report {
	x.mu.Lock()
	defer x.mu.Unlock()
	return x.last
}

// Running reports whether a pass is running.
func (x *Identifier) Running() bool {
	x.mu.Lock()
	defer x.mu.Unlock()
	return x.running
}

// Run makes a pass at start, then only when woken (new items indexed, a scan) and once a
// day on the aligned background cycle (retries of titles not found, the library). While
// titles wait it goes on: at once for the catalogs, a minute later for the live providers'
// next allowance. With nothing to do it does not touch the databases.
func (x *Identifier) Run(ctx context.Context, daily time.Duration) {
	if daily <= 0 {
		daily = 24 * time.Hour
	}
	x.mu.Lock()
	if x.wake == nil {
		x.wake = make(chan struct{}, 1)
	}
	wake := x.wake
	x.mu.Unlock()
	for ctx.Err() == nil {
		if x.Guard.Wait(ctx) != nil {
			return
		}
		rep := x.Pass(ctx)
		var more <-chan time.Time
		switch {
		case rep.LastErr != "":
		case rep.Local >= x.batch():
			more = time.After(time.Second) // more titles waiting for the catalogs
		case rep.Live > 0:
			more = time.After(time.Minute) // the live providers' next allowance
		}
		t := time.NewTimer(time.Until(schedule.Next(x.now(), daily)))
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-wake:
		case <-more:
		case <-t.C:
			x.mu.Lock()
			x.lastLibrary, x.lastExpire = time.Time{}, time.Time{} // the daily pass looks at everything
			x.mu.Unlock()
		}
		t.Stop()
	}
}

// liveBudget takes up to n live lookups from this minute's allowance.
func (x *Identifier) liveBudget(n int) int {
	if len(x.Live) == 0 || x.LivePerMinute == nil {
		return 0
	}
	per := x.LivePerMinute()
	if per <= 0 {
		return 0
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	now := x.now()
	if now.Sub(x.window) >= time.Minute {
		x.window, x.liveUsed = now, 0
	}
	n = min(n, per-x.liveUsed)
	if n < 0 {
		n = 0
	}
	x.liveUsed += n
	return n
}

// giveBack returns unused live lookups to this minute's allowance.
func (x *Identifier) giveBack(n int) {
	x.mu.Lock()
	x.liveUsed = max(x.liveUsed-n, 0)
	x.mu.Unlock()
}

// liveOn reports whether live lookups are configured at all.
func (x *Identifier) liveOn() bool {
	return len(x.Live) > 0 && x.LivePerMinute != nil && x.LivePerMinute() > 0
}

// Pass identifies what is waiting: subjects of new items in the catalogs, then live the
// ones the catalogs did not know, then (every half hour) library items without ids.
func (x *Identifier) Pass(ctx context.Context) Report {
	x.mu.Lock()
	if x.running {
		x.mu.Unlock()
		return Report{}
	}
	x.running = true
	x.mu.Unlock()
	rep := Report{At: x.now()}
	start := time.Now()
	err := x.pass(ctx, &rep)
	if err != nil && ctx.Err() == nil {
		rep.LastErr = err.Error()
		x.log().Warn("identification pass failed", "err", err)
	}
	rep.Duration = time.Since(start)
	if rep.Local+rep.Live+rep.Library > 0 {
		x.log().Debug("identification pass", "local", rep.Local, "live", rep.Live, "matched", rep.Matched,
			"library", rep.Library, "took", rep.Duration.Round(time.Millisecond))
	}
	x.mu.Lock()
	x.running, x.last = false, rep
	x.mu.Unlock()
	return rep
}

func (x *Identifier) pass(ctx context.Context, rep *Report) error {
	for {
		n, err := x.Index.BackfillSubjects(ctx, 1000)
		if err != nil {
			return err
		}
		if n == 0 {
			break
		}
	}
	// Titles not found are tried again after a while: looked at once a day, not every pass.
	x.mu.Lock()
	expire := x.now().Sub(x.lastExpire) >= 24*time.Hour
	if expire {
		x.lastExpire = x.now()
	}
	x.mu.Unlock()
	if expire {
		if _, err := x.Index.ExpireIdents(ctx, x.now().Add(-x.retryAfter())); err != nil {
			return err
		}
	}
	var found []store.Ident

	// 1. The catalogs, for titles never checked.
	pending, err := x.Index.PendingSubjects(ctx, x.batch())
	if err != nil {
		return err
	}
	liveOn := x.liveOn()
	var out []store.Ident
	for _, it := range pending {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		id, err := x.identify(ctx, x.Local, it.Parsed, ViaLocal)
		if err != nil {
			return err
		}
		id.Subject = it.Subject
		id.Live = !liveOn // without live providers there is nothing more to try
		out = append(out, id)
		rep.Local++
	}
	if err := x.save(ctx, out, &found, rep); err != nil {
		return err
	}

	// 2. The live providers, for what the catalogs did not know.
	if n := x.liveBudget(x.batch()); n > 0 {
		waiting, err := x.Index.LivePending(ctx, n)
		if err != nil {
			x.giveBack(n)
			return err
		}
		x.giveBack(n - len(waiting))
		out = out[:0]
		var liveErr error
		for i, it := range waiting {
			if ctx.Err() != nil {
				break
			}
			id, err := x.identify(ctx, x.Live, it.Parsed, ViaLive)
			if err != nil {
				// A provider failing (rate limit, network): try again next minute.
				x.giveBack(len(waiting) - i)
				liveErr = err
				break
			}
			id.Subject, id.Live = it.Subject, true
			out = append(out, id)
			rep.Live++
		}
		if err := x.save(ctx, out, &found, rep); err != nil {
			return err
		}
		if liveErr != nil {
			x.log().Debug("live identification paused", "err", liveErr)
		}
	}
	if len(found) > 0 && x.Identified != nil {
		x.Identified(ctx, found)
	}

	// 3. The library, once a day (or after a scan).
	x.mu.Lock()
	due := x.App.DB != nil && x.now().Sub(x.lastLibrary) >= 24*time.Hour
	if due {
		x.lastLibrary = x.now()
	}
	x.mu.Unlock()
	if due {
		n, err := x.library(ctx)
		rep.Library = n
		if err != nil {
			return err
		}
	}
	return nil
}

func (x *Identifier) save(ctx context.Context, ids []store.Ident, found *[]store.Ident, rep *Report) error {
	if err := x.Index.SaveIdents(ctx, ids); err != nil {
		return err
	}
	for _, id := range ids {
		if id.Status == store.IdentMatched {
			*found = append(*found, id)
			rep.Matched++
		}
	}
	return nil
}

// identify looks a parsed name up in the providers. A name parsed as a movie that no
// provider knows as one is looked up as a series too (names without a category are
// guessed). Only errors that are not "not found" or "not configured" are returned.
func (x *Identifier) identify(ctx context.Context, provs []core.MetadataProvider, p core.Parsed, via string) (store.Ident, error) {
	id := store.Ident{Kind: p.Kind, Status: store.IdentNone, Via: via, At: x.now()}
	opts := LookupOptions{Splits: via == ViaLocal}
	if x.Language != nil {
		opts.Language = x.Language()
	}
	r, prov, kind, err := LookupWith(ctx, provs, p, opts)
	if err != nil {
		return id, err
	}
	if prov == nil {
		return id, nil
	}
	id.Kind, id.Status, id.Key, id.IDs = kind, store.IdentMatched, KeyOf(prov, r), r.IDs
	id.Title, id.Year, id.Poster = r.Title, r.Year, r.ImageRefs["poster"]
	return id, nil
}

// Lookup asks the providers of the parsed kind, one by one, and returns the first result
// that is the title the name speaks of (media.Identifies) with the provider that gave it
// (nil = none) and its kind. Every provider is asked in turn: a catalog that knows other
// titles with the same words does not hide the next one. An error is returned only when
// every provider asked failed (a provider that is down does not stop the others).
func Lookup(ctx context.Context, provs []core.MetadataProvider, p core.Parsed) (core.Entity, core.MetadataProvider, core.MediaKind, error) {
	return LookupWith(ctx, provs, p, LookupOptions{})
}

// articles are never a title of their own when a name is split in two.
var articles = map[string]bool{"the": true, "a": true, "an": true, "el": true, "la": true, "los": true, "las": true,
	"un": true, "una": true, "le": true, "les": true, "il": true, "lo": true, "der": true, "die": true, "das": true}

// LookupOptions are the ways LookupWith may try a name besides its title.
type LookupOptions struct {
	// Language asks the providers for the titles in it too (Query.Language).
	Language string
	// Splits tries a name of two to four words that may hold two titles side by side
	// ("Animales Animals"): each part, accepted only when both parts are titles of the same
	// result. Meant for the local catalogs (each try is a query).
	Splits bool
}

// LookupWith is Lookup trying, after the name's title, its alternative titles ("Animales
// (Animals)"), the title with its numerals written the other way ("II" and "2") and, with
// Splits, the parts of a name that holds two titles.
func LookupWith(ctx context.Context, provs []core.MetadataProvider, p core.Parsed, o LookupOptions) (core.Entity, core.MetadataProvider, core.MediaKind, error) {
	kinds := []core.MediaKind{p.Kind}
	if p.Kind == core.KindMovie {
		kinds = append(kinds, core.KindTV)
	}
	type try struct {
		title string
		both  string // with a split: the other part, that must be a title of the result too
	}
	var tries []try
	seen := map[string]bool{}
	add := func(t, both string) {
		n := textnorm.Title(t)
		if n != "" && !seen[n+"|"+both] {
			seen[n+"|"+both] = true
			tries = append(tries, try{t, both})
		}
	}
	add(p.Title, "")
	for _, t := range p.AltTitles {
		add(t, "")
	}
	for _, t := range append([]string{p.Title}, p.AltTitles...) {
		if v := textnorm.Numerals(t); v != "" {
			add(v, "")
		}
	}
	// Two titles side by side come from two languages: only with a library language other
	// than English, and never with a part that is only an article ("The", "El").
	if prefix, _, _ := strings.Cut(o.Language, "-"); o.Splits && o.Language != "" && !strings.EqualFold(prefix, "en") &&
		p.Artist == "" && p.Author == "" {
		if w := strings.Fields(p.Title); len(w) >= 2 && len(w) <= 4 {
			for i := 1; i < len(w); i++ {
				left, right := strings.Join(w[:i], " "), strings.Join(w[i:], " ")
				if articles[textnorm.Title(left)] || articles[textnorm.Title(right)] {
					continue
				}
				add(left, right)
				add(right, left)
			}
		}
	}
	var errs []error
	answered := false
	for _, t := range tries {
		pt := p
		pt.Title = t.title
		// A colon would read as "<provider>:<id>" in some providers.
		text := strings.ReplaceAll(t.title, ":", " ")
		if who := strings.TrimSpace(p.Artist + p.Author); who != "" {
			text = who + " - " + text
		}
		for _, k := range kinds {
			for _, prov := range provs {
				if !slicesHas(prov.Kinds(), k) {
					continue
				}
				res, err := prov.Lookup(ctx, core.Query{Kind: k, Text: text, Year: p.Year, Platform: p.Platform, Language: o.Language})
				if err != nil {
					if !errors.Is(err, catalog.ErrNotConfigured) && !errors.Is(err, core.ErrNotFound) && ctx.Err() == nil {
						errs = append(errs, err)
					}
					continue
				}
				answered = true
				// Only titles of the kind asked for: a provider serving several kinds must not
				// turn a movie into a book.
				res = slices.DeleteFunc(res, func(e core.Entity) bool { return e.Kind != "" && e.Kind != k })
				for _, r := range res {
					if !media.Identifies(r, pt) {
						continue
					}
					if t.both != "" && !slices.Contains(media.AltTitles(r), textnorm.Title(t.both)) {
						continue // one part only: not a name holding two titles of it
					}
					return r, prov, k, nil
				}
			}
		}
	}
	if answered {
		return core.Entity{}, nil, p.Kind, nil
	}
	return core.Entity{}, nil, p.Kind, errors.Join(errs...)
}

func slicesHas(list []core.MediaKind, k core.MediaKind) bool {
	for _, v := range list {
		if v == k {
			return true
		}
	}
	return false
}

// KeyOf is the "<provider>:<id>" to add a result by: the key of a keyed provider (tvmaze,
// anilist, libretro...), else catalog.Key (tmdb, mbid, olid, isbn), else its IMDb id, else
// its first id.
func KeyOf(prov core.MetadataProvider, r core.Entity) string {
	if ik, ok := prov.(core.IDKeyer); ok && ik.IDKey() != "" && r.IDs[ik.IDKey()] != "" {
		return ik.IDKey() + ":" + r.IDs[ik.IDKey()]
	}
	if k := catalog.Key(r); k != "" {
		return k
	}
	if v := r.IDs["imdb"]; v != "" {
		return "imdb:" + v
	}
	keys := make([]string, 0, len(r.IDs))
	for k, v := range r.IDs {
		if v != "" {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	if len(keys) > 0 {
		return keys[0] + ":" + r.IDs[keys[0]]
	}
	return ""
}

// library identifies top-level library items without provider ids, each at most once per
// RetryAfter. It returns how many it identified.
func (x *Identifier) library(ctx context.Context) (int, error) {
	ents, err := x.App.Entities(ctx, store.EntityFilter{ParentID: -1})
	if err != nil {
		return 0, err
	}
	n := 0
	for _, e := range ents {
		if ctx.Err() != nil {
			return n, ctx.Err()
		}
		if len(nonEmpty(e.IDs)) > 0 {
			continue
		}
		if at, _ := strconv.ParseInt(e.Extra[ExtraChecked], 10, 64); at > 0 && x.now().Sub(time.Unix(at, 0)) < x.retryAfter() {
			continue
		}
		ok, err := x.entity(ctx, e)
		if err != nil {
			x.log().Debug("library identification", "entity_id", e.ID, "err", err)
		}
		if ok {
			n++
		}
	}
	return n, nil
}

func nonEmpty(m map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range m {
		if v != "" {
			out[k] = v
		}
	}
	return out
}

// entity identifies one library item: catalogs first, then live within the allowance.
func (x *Identifier) entity(ctx context.Context, e core.Entity) (bool, error) {
	p := core.Parsed{Kind: e.Kind, Title: e.Title, Year: e.Year, Artist: e.Extra["artist"], Author: e.Extra["author"],
		Platform: e.Extra["platform"]}
	markChecked := func() error {
		e.Extra[ExtraChecked] = strconv.FormatInt(x.now().Unix(), 10)
		_, err := x.App.SaveEntity(ctx, e)
		return err
	}
	only := func(r core.Entity, prov core.MetadataProvider, kind core.MediaKind, err error) (core.Entity, core.MetadataProvider, error) {
		if kind != e.Kind { // a library item keeps its kind
			return r, nil, err
		}
		return r, prov, err
	}
	r, prov, err := only(Lookup(ctx, x.Local, p))
	if err != nil {
		return false, err
	}
	if prov == nil && x.liveBudget(1) == 1 {
		if r, prov, err = only(Lookup(ctx, x.Live, p)); err != nil {
			x.giveBack(1)
			return false, err
		}
	}
	if prov == nil {
		return false, markChecked()
	}
	key := KeyOf(prov, r)
	full := &r
	if x.Details != nil && key != "" {
		if d, err := x.Details.Get(ctx, e.Kind, catalog.GetID(key)); err == nil && d != nil {
			full = d
		}
	}
	// Already in the library under another folder: leave both alone.
	for pk, pv := range nonEmpty(full.IDs) {
		if other, err := x.App.EntityByProviderID(ctx, e.Kind, pk, pv); err == nil && other.ID != e.ID {
			e.Extra["ident_duplicate_of"] = strconv.FormatInt(other.ID, 10)
			return false, markChecked()
		}
	}
	e.IDs = map[string]string{}
	catalog.Fill(&e, full.IDs, full.ImageRefs, full.Extra)
	delete(e.Extra, catalog.ExtraLookupKey)
	delete(e.Extra, ExtraChecked)
	if e.Overview == "" {
		e.Overview = full.Overview
	}
	if e.Year == 0 {
		e.Year = full.Year
	}
	if _, err := x.App.SaveEntity(ctx, e); err != nil {
		return false, err
	}
	if err := x.children(ctx, e, full.Children); err != nil {
		return true, err
	}
	_ = x.App.AddHistory(ctx, e.ID, "identified", e.Title, map[string]string{"by": "identification", "as": key, "title": full.Title})
	x.log().Info("library item identified", "entity_id", e.ID, "title", e.Title, "as", key)
	return true, nil
}

// children completes the episodes of an identified series: the ones found on disk get their
// titles and air dates, the others are added (not monitored, as a scan adds them).
func (x *Identifier) children(ctx context.Context, parent core.Entity, kids []core.Entity) error {
	if len(kids) == 0 {
		return nil
	}
	have, err := x.App.Entities(ctx, store.EntityFilter{ParentID: parent.ID})
	if err != nil {
		return err
	}
	byNum := map[[2]int]core.Entity{}
	for _, h := range have {
		byNum[[2]int{h.Season, h.Episode}] = h
	}
	for _, k := range kids {
		h, ok := byNum[[2]int{k.Season, k.Episode}]
		if !ok {
			k.ID, k.Kind, k.ParentID = 0, parent.Kind, parent.ID
			if _, err := x.App.SaveEntity(ctx, k); err != nil {
				return err
			}
			continue
		}
		if h.Title == "" {
			h.Title = k.Title
		}
		if h.Overview == "" {
			h.Overview = k.Overview
		}
		catalog.Fill(&h, k.IDs, k.ImageRefs, k.Extra)
		if _, err := x.App.SaveEntity(ctx, h); err != nil {
			return err
		}
	}
	return nil
}
