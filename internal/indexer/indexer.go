// Package indexer runs one poller per source: it polls on the source's interval, parses what
// arrives, stores it in index.db (dedupe by source+guid) and tells the engine about new items.
// Errors back off exponentially; Retry-After and FloodWait are honoured.
package indexer

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/kit/events"
	"github.com/macklus/arrgo/internal/kit/load"
	"github.com/macklus/arrgo/internal/kit/schedule"
	"github.com/macklus/arrgo/internal/media/parse"
	"github.com/macklus/arrgo/internal/store"
)

// Factory builds a core.Source from its stored settings.
type Factory func(c store.Component) (core.Source, error)

// ParseFunc parses a title, with the category hint and an optional forced kind.
type ParseFunc func(title string, category int, kind core.MediaKind) (core.Parsed, bool)

// DefaultParse guesses the kind from the category, or uses the forced kind.
func DefaultParse(title string, category int, kind core.MediaKind) (core.Parsed, bool) {
	switch kind {
	case core.KindMovie:
		return parse.Movie(title)
	case core.KindTV:
		return parse.TV(title)
	case core.KindMusic:
		return parse.Music(title)
	case core.KindBook:
		return parse.Book(title)
	case core.KindGame:
		return parse.GameIn(title, category)
	}
	return parse.Guess(title, category)
}

// BacklogPause is the wait between polls while a source reports more to read (HasMore).
var BacklogPause = 3 * time.Second

// Status is what the UI and the health checks show for a source.
type Status struct {
	ID        int64
	Name      string
	Type      string
	LastPoll  time.Time
	LastOK    time.Time
	LastError string
	Failures  int
	NextPoll  time.Time
	Items     int  // items returned by the last poll
	Polling   bool // a poll is running or was asked for with PollNow
	CanLoad   bool // the source supports Load all (core.Backfiller)
	Loading   bool // Load all is running
	Loaded    int  // items read by the running Load all
}

type poller struct {
	comp   store.Component
	src    core.Source
	lang   string // the language of everything this source has ("" = said by each release)
	kind   core.MediaKind
	cancel context.CancelFunc
	ctx    context.Context
	wake   chan struct{}
	st     Status
}

// Manager owns the pollers.
type Manager struct {
	Index     store.Index
	App       store.App
	Factories map[string]Factory
	Parse     ParseFunc
	Events    *events.Hub
	Log       *slog.Logger
	// Workers is how many names are parsed at once (0 = one per CPU).
	Workers int
	// Guard pauses the loads of whole sources and the re-parses while the machine is busy
	// (nil = never).
	Guard *load.Guard
	// OnNew is called with every batch of polled items, after they are stored.
	OnNew func(ctx context.Context, items []store.IndexedItem)
	// Now and MinBackoff are replaceable in tests.
	MinBackoff time.Duration
	MaxBackoff time.Duration

	mu sync.Mutex

	reparsing, reparseAgain atomic.Bool
	pollers                 map[int64]*poller
	ctx                     context.Context
}

// SourceLanguage applies the language a source says all its releases are in (lang, "" =
// none): it replaces what the release name left unsaid, which the parser reads as English
// ("en"), and keeps a language the name does say (another one, or "multi").
func SourceLanguage(p core.Parsed, lang string) core.Parsed {
	if lang != "" && (p.Lang == "" || p.Lang == "en") {
		p.Lang = lang
	}
	return p
}

// sourceLanguage is the language set on a source ("" = none, or not running).
func (m *Manager) sourceLanguage(id int64) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if p, ok := m.pollers[id]; ok {
		return p.lang
	}
	return ""
}

func (m *Manager) parse(title string, cat int, kind core.MediaKind) (core.Parsed, bool) {
	if m.Parse != nil {
		return m.Parse(title, cat, kind)
	}
	return DefaultParse(title, cat, kind)
}

// Start loads the enabled sources and starts their pollers. It returns at once.
func (m *Manager) Start(ctx context.Context) error {
	m.mu.Lock()
	m.ctx = ctx
	m.mu.Unlock()
	if m.MinBackoff == 0 {
		m.MinBackoff = time.Minute
	}
	if m.MaxBackoff == 0 {
		m.MaxBackoff = 6 * time.Hour
	}
	go m.reparse(ctx)
	return m.Reload(ctx)
}

// Reload stops every poller and starts the enabled ones again (after settings change).
func (m *Manager) Reload(ctx context.Context) error {
	comps, err := m.App.Components(ctx, store.TableSources)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	oldLang := map[int64]string{}
	for id, p := range m.pollers {
		p.cancel()
		oldLang[id] = p.lang
	}
	started := len(m.pollers) > 0
	m.pollers = map[int64]*poller{}
	if m.ctx == nil {
		return nil
	}
	// A source whose language changed: what it already indexed is parsed again with it.
	relang := false
	for _, c := range comps {
		lang := strings.TrimSpace(c.Get("language"))
		if old, ok := oldLang[c.ID]; c.Enabled && (ok && old != lang || !ok && started && lang != "") {
			if err := m.Index.MarkSourceStale(ctx, c.ID); err != nil {
				m.Log.Warn("source language: items not parsed again", "source", c.Name, "err", err)
				continue
			}
			relang = true
		}
	}
	if relang {
		go m.reparse(m.ctx)
	}
	var errs []error
	for _, c := range comps {
		if !c.Enabled {
			continue
		}
		src, err := m.build(c)
		if err != nil {
			errs = append(errs, fmt.Errorf("source %s: %w", c.Name, err))
			m.Log.Warn("source not started", "source", c.Name, "err", err)
			continue
		}
		pctx, cancel := context.WithCancel(m.ctx)
		_, canLoad := src.(core.Backfiller)
		p := &poller{comp: c, src: src, kind: core.MediaKind(c.Get("kind")), lang: strings.TrimSpace(c.Get("language")), cancel: cancel, ctx: pctx, wake: make(chan struct{}, 1),
			st: Status{ID: c.ID, Name: c.Name, Type: c.Type, CanLoad: canLoad}}
		m.pollers[c.ID] = p
		go m.run(pctx, p)
		if canLoad && m.App.Setting(ctx, backfillKey(c.ID), "") != "" {
			p.st.Loading = true
			go m.backfill(pctx, p) // a Load all interrupted by a restart or a settings change
		}
	}
	return errors.Join(errs...)
}

// Build creates the source of a component (used by "test" buttons too).
func (m *Manager) build(c store.Component) (core.Source, error) {
	f, ok := m.Factories[c.Type]
	if !ok {
		return nil, fmt.Errorf("unknown source type %q", c.Type)
	}
	return f(c)
}

// Build is the exported form of build, for settings tests.
func (m *Manager) Build(c store.Component) (core.Source, error) { return m.build(c) }

// PollNow wakes the poller of a source (0 = all).
func (m *Manager) PollNow(id int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for pid, p := range m.pollers {
		if id == 0 || id == pid {
			p.st.Polling = true
			select {
			case p.wake <- struct{}{}:
			default:
			}
		}
	}
}

func backfillKey(id int64) string { return "backfill." + strconv.FormatInt(id, 10) }

// LoadAll starts reading everything a source already has (core.Backfiller), page by page
// in the background. It can take long and providers may rate-limit it: FloodWait and
// Retry-After are honoured. The progress survives restarts.
func (m *Manager) LoadAll(ctx context.Context, id int64) error {
	m.mu.Lock()
	p, ok := m.pollers[id]
	if !ok {
		m.mu.Unlock()
		return errors.New("the source is not running: enable it first")
	}
	if !p.st.CanLoad {
		m.mu.Unlock()
		return errors.New("this source type cannot load its existing content")
	}
	if p.st.Loading {
		m.mu.Unlock()
		return nil
	}
	p.st.Loading, p.st.Loaded = true, 0
	m.mu.Unlock()
	if err := m.App.SetSetting(ctx, backfillKey(id), "t:"); err != nil {
		return err
	}
	go m.backfill(p.ctx, p)
	return nil
}

// backfill runs a Load all to the end, resuming from the stored token.
func (m *Manager) backfill(ctx context.Context, p *poller) {
	bf := p.src.(core.Backfiller)
	key := backfillKey(p.comp.ID)
	token := strings.TrimPrefix(m.App.Setting(ctx, key, "t:"), "t:")
	finish := func(errMsg string) {
		if ctx.Err() != nil {
			return // stopped by a reload: the stored token resumes it
		}
		_ = m.App.SetSetting(context.WithoutCancel(ctx), key, "")
		m.setStatus(p, func(s *Status) {
			s.Loading = false
			if errMsg != "" {
				s.LastError = "Load all: " + errMsg
			}
		})
		m.Log.Info("load all finished", "source", p.comp.Name, "err", errMsg)
	}
	m.Log.Info("load all started", "source", p.comp.Name)
	prevFirst, failures, loaded := "", 0, 0
	for {
		items, next, err := bf.Backfill(ctx, token)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			wait := backoff(m.MinBackoff, m.MaxBackoff, failures+1)
			var ra *core.RetryAfterError
			if errors.As(err, &ra) {
				wait = ra.After // a rate limit is not a failure: wait and go on
			} else if failures++; failures > 5 {
				finish(err.Error())
				return
			}
			m.Log.Warn("load all paused", "source", p.comp.Name, "err", err, "retry_in", wait)
			if !sleep(ctx, wait) {
				return
			}
			continue
		}
		failures = 0
		// An indexer that ignores offsets returns its first page again: nothing new, stop.
		if len(items) > 0 && items[0].GUID == prevFirst {
			finish("")
			return
		}
		if len(items) > 0 {
			prevFirst = items[0].GUID
		}
		_, fresh, err := m.store(ctx, p.comp.ID, p.kind, items)
		if err != nil {
			finish(err.Error())
			return
		}
		if len(fresh) > 0 && m.OnNew != nil {
			m.OnNew(ctx, fresh)
		}
		m.setStatus(p, func(s *Status) { s.Loaded += len(items) })
		if loaded += len(items); m.limitReached(ctx, loaded) {
			finish("")
			return
		}
		if next == "" {
			finish("")
			return
		}
		token = next
		if err := m.App.SetSetting(ctx, key, "t:"+token); err != nil {
			finish(err.Error())
			return
		}
		if !sleep(ctx, BacklogPause) || m.Guard.Wait(ctx) != nil {
			return
		}
	}
}

// each runs fn(0..n-1) on the workers (one per CPU when not set): parsing a name runs the
// Sonarr/Radarr regexes (about a millisecond each), and polls and re-parses come in thousands.
func (m *Manager) each(n int, fn func(i int)) {
	workers := m.Workers
	if workers <= 0 {
		workers = runtime.GOMAXPROCS(0)
	}
	workers = min(workers, n)
	if workers <= 1 {
		for i := 0; i < n; i++ {
			fn(i)
		}
		return
	}
	var next atomic.Int64
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := int(next.Add(1) - 1); i < n; i = int(next.Add(1) - 1) {
				fn(i)
			}
		}()
	}
	wg.Wait()
}

func sleep(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

// Statuses returns the state of every running poller.
func (m *Manager) Statuses() []Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Status, 0, len(m.pollers))
	for _, p := range m.pollers {
		out = append(out, p.st)
	}
	return out
}

func (m *Manager) setStatus(p *poller, fn func(*Status)) {
	m.mu.Lock()
	fn(&p.st)
	m.mu.Unlock()
}

func (m *Manager) run(ctx context.Context, p *poller) {
	interval := time.Duration(p.comp.Interval) * time.Second
	if interval <= 0 {
		interval = schedule.Cycle
	}
	failures := 0
	for {
		m.setStatus(p, func(s *Status) { s.Polling = true })
		n, err := m.PollOnce(ctx, p)
		now := time.Now()
		// Polls are aligned to the wall clock: every source with the same interval is read at
		// the same instant, so the disks wake once per cycle.
		wait := time.Until(schedule.Next(now, interval))
		if err != nil {
			failures++
			wait = backoff(m.MinBackoff, m.MaxBackoff, failures)
			var ra *core.RetryAfterError
			if errors.As(err, &ra) && ra.After > wait {
				wait = ra.After
			}
			if failures == 1 {
				m.Log.Warn("poll failed", "source", p.comp.Name, "err", err, "retry_in", wait)
			} else {
				m.Log.Debug("poll failed again", "source", p.comp.Name, "failures", failures, "err", err, "retry_in", wait)
			}
		} else {
			if failures > 0 {
				m.Log.Info("source back", "source", p.comp.Name)
			}
			failures = 0
		}
		// A source with a backlog (the history of a Telegram channel) goes on soon, and is
		// still shown as polling.
		more := false
		if b, ok := p.src.(interface{ HasMore() bool }); ok && err == nil && b.HasMore() && m.App.DebugLimit(ctx) == 0 {
			more, wait = true, BacklogPause
		}
		m.setStatus(p, func(s *Status) {
			s.LastPoll, s.Failures, s.NextPoll, s.Polling = now, failures, now.Add(wait), more
			if err != nil {
				s.LastError = err.Error()
			} else {
				s.LastOK, s.LastError, s.Items = now, "", n
			}
		})
		t := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-p.wake:
			t.Stop()
		case <-t.C:
		}
	}
}

// limitReached reports whether the debug mode's item limit is reached.
func (m *Manager) limitReached(ctx context.Context, n int) bool {
	limit := m.App.DebugLimit(ctx)
	return limit > 0 && n >= limit
}

func backoff(min, max time.Duration, failures int) time.Duration {
	d := min
	for i := 1; i < failures && d < max; i++ {
		d *= 2
	}
	if d > max {
		d = max
	}
	return d
}

// PollOnce polls one source, stores and announces the items. It returns how many arrived.
func (m *Manager) PollOnce(ctx context.Context, p *poller) (n int, err error) {
	// Sources parse remote data: a panic there is this source's error, not the end of arrgo.
	defer func() {
		if r := recover(); r != nil {
			m.Log.Error("source panicked", "source", p.comp.Name, "panic", r, "stack", string(debug.Stack()))
			n, err = 0, fmt.Errorf("internal error while reading the source: %v", r)
		}
	}()
	cursor, err := m.Index.Cursor(ctx, p.comp.ID)
	if err != nil {
		return 0, err
	}
	items, next, err := p.src.Poll(ctx, cursor)
	if err != nil {
		return 0, err
	}
	if limit := m.App.DebugLimit(ctx); limit > 0 && len(items) > limit {
		items = items[:limit] // debug mode: a few items of each source
	}
	_, stored, err := m.store(ctx, p.comp.ID, p.kind, items)
	if err != nil {
		return 0, err
	}
	if err := m.Index.SetCursor(ctx, p.comp.ID, next); err != nil {
		return 0, err
	}
	if len(stored) > 0 {
		m.Log.Debug("polled", "source", p.comp.Name, "items", len(stored))
		m.Events.Publish(events.TopicItems, map[string]any{"source": p.comp.Name, "count": len(stored)})
		if m.OnNew != nil {
			m.OnNew(ctx, stored)
		}
	}
	return len(items), nil
}

// store parses and upserts items. It returns them all, and apart the ones not indexed
// before (only those are announced: a feed that returns the same releases every time
// triggers nothing).
func (m *Manager) store(ctx context.Context, sourceID int64, kind core.MediaKind, items []core.Item) (all, fresh []store.IndexedItem, err error) {
	if len(items) == 0 {
		return nil, nil, nil
	}
	lang := m.sourceLanguage(sourceID)
	m.each(len(items), func(i int) {
		items[i].SourceID = sourceID
		if p, ok := m.parse(items[i].Title, items[i].Category, kind); ok {
			items[i].Parsed = SourceLanguage(p, lang)
		}
	})
	idx, err := m.Index.UpsertParsed(ctx, items, parse.CurrentVersion())
	if err != nil {
		return nil, nil, err
	}
	now := time.Now()
	all = make([]store.IndexedItem, len(items))
	for i, it := range items {
		all[i] = store.IndexedItem{Item: it, SeenAt: now}
	}
	for _, i := range idx {
		fresh = append(fresh, all[i])
	}
	return all, fresh, nil
}

// Search runs an active search on every running source that supports it, stores the
// results in the index and returns them.
func (m *Manager) Search(ctx context.Context, q core.Query) ([]store.IndexedItem, error) {
	m.mu.Lock()
	ps := make([]*poller, 0, len(m.pollers))
	for _, p := range m.pollers {
		ps = append(ps, p)
	}
	m.mu.Unlock()
	var wg sync.WaitGroup
	var mu sync.Mutex
	var all []store.IndexedItem
	var errs []error
	for _, p := range ps {
		wg.Add(1)
		go func(p *poller) {
			defer wg.Done()
			sctx, cancel := context.WithTimeout(ctx, 90*time.Second)
			defer cancel()
			items, err := p.src.Search(sctx, q)
			if errors.Is(err, core.ErrUnsupported) {
				return
			}
			if err != nil {
				mu.Lock()
				errs = append(errs, fmt.Errorf("%s: %w", p.comp.Name, err))
				mu.Unlock()
				return
			}
			kind := p.kind
			if kind == "" {
				kind = q.Kind
			}
			stored, _, err := m.store(sctx, p.comp.ID, kind, items)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				errs = append(errs, err)
				return
			}
			all = append(all, stored...)
		}(p)
	}
	wg.Wait()
	if len(all) == 0 && len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	for _, e := range errs {
		m.Log.Warn("search failed", "err", e)
	}
	return all, nil
}

// Reparse parses again, in the background, the items indexed with an older parser
// version or older parse rules.
func (m *Manager) Reparse() {
	m.mu.Lock()
	ctx := m.ctx
	m.mu.Unlock()
	if ctx != nil {
		go m.reparse(ctx)
	}
}

// reparse updates items parsed by an older parser version.
func (m *Manager) reparse(ctx context.Context) {
	if !m.reparsing.CompareAndSwap(false, true) {
		m.reparseAgain.Store(true) // the running pass starts over when it ends
		return
	}
	defer m.reparsing.Store(false)
	for {
		m.reparseAgain.Store(false)
		m.reparsePass(ctx)
		if !m.reparseAgain.Load() || ctx.Err() != nil {
			return
		}
	}
}

func (m *Manager) reparsePass(ctx context.Context) {
	// The kind a source is forced to (games, say) applies again, as on the first parse.
	kinds := map[int64]core.MediaKind{}
	langs := map[int64]string{}
	m.mu.Lock()
	for id, p := range m.pollers {
		kinds[id], langs[id] = p.kind, p.lang
	}
	m.mu.Unlock()
	for m.Guard.Wait(ctx) == nil {
		stale, err := m.Index.Stale(ctx, parse.CurrentVersion(), 1000)
		if err != nil || len(stale) == 0 {
			return
		}
		items := make([]core.Item, len(stale))
		m.each(len(stale), func(i int) {
			items[i] = stale[i].Item
			if p, ok := m.parse(stale[i].Title, 0, kinds[stale[i].SourceID]); ok {
				items[i].Parsed = SourceLanguage(p, langs[stale[i].SourceID])
			} else {
				items[i].Parsed = core.Parsed{Title: stale[i].Title}
			}
		})
		if _, err := m.Index.UpsertParsed(ctx, items, parse.CurrentVersion()); err != nil {
			m.Log.Warn("reparse failed", "err", err)
			return
		}
	}
}

// Purge drops items older than retention that match nothing in the library: neither by
// title nor identified as one of its items.
func (m *Manager) Purge(ctx context.Context, retention time.Duration) (int64, error) {
	ents, err := m.App.Entities(ctx, store.EntityFilter{ParentID: -1})
	if err != nil {
		return 0, err
	}
	var keep, keepIDs []string
	seen := map[string]bool{}
	for _, e := range ents {
		for _, t := range []string{e.Title, e.Extra["original_title"]} {
			n := normTitle(t)
			if n != "" && !seen[n] {
				seen[n] = true
				keep = append(keep, n)
			}
		}
		for p, id := range e.IDs {
			if k := p + ":" + id; id != "" && !seen[k] {
				seen[k] = true
				keepIDs = append(keepIDs, k)
			}
		}
	}
	return m.Index.Purge(ctx, time.Now().Add(-retention), keep, keepIDs)
}
