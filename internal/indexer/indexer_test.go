package indexer

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/kit/events"
	"github.com/macklus/arrgo/internal/store"
)

type fakeSource struct {
	mu    sync.Mutex
	polls int
	fail  error
	items []core.Item
}

func (f *fakeSource) Name() string { return "fake" }
func (f *fakeSource) Poll(ctx context.Context, cursor string) ([]core.Item, string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.polls++
	if f.fail != nil {
		return nil, cursor, f.fail
	}
	return f.items, "c1", nil
}
func (f *fakeSource) Search(ctx context.Context, q core.Query) ([]core.Item, error) {
	return []core.Item{{GUID: "s1", Title: q.Text + ".2021.1080p.WEB-DL-GRP", Ref: "magnet:?s1"}}, nil
}

func setup(t *testing.T, src *fakeSource) (*Manager, chan []store.IndexedItem) {
	ctx := context.Background()
	dir := t.TempDir()
	app, _ := store.OpenMigrated(ctx, filepath.Join(dir, "app.db"), "app")
	idx, _ := store.OpenMigrated(ctx, filepath.Join(dir, "index.db"), "index")
	t.Cleanup(func() { app.Close(); idx.Close() })
	a := store.App{DB: app}
	a.SaveComponent(ctx, store.TableSources, store.Component{Name: "f", Type: "fake", Enabled: true, Interval: 3600})
	got := make(chan []store.IndexedItem, 10)
	m := &Manager{Index: store.Index{DB: idx}, App: a, Events: events.New(), Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Factories:  map[string]Factory{"fake": func(store.Component) (core.Source, error) { return src, nil }},
		OnNew:      func(_ context.Context, items []store.IndexedItem) { got <- items },
		MinBackoff: 20 * time.Millisecond, MaxBackoff: 40 * time.Millisecond}
	return m, got
}

func TestPollStoresAndAnnounces(t *testing.T) {
	src := &fakeSource{items: []core.Item{{GUID: "g1", Title: "Dune.2021.1080p.WEB-DL-GRP", Ref: "magnet:?1", Category: 2000}}}
	m, got := setup(t, src)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := m.Start(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case items := <-got:
		if len(items) != 1 || items[0].Parsed.Quality != "WEBDL-1080p" || items[0].Parsed.Kind != core.KindMovie {
			t.Fatalf("items %+v", items)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no items announced")
	}
	found, _ := m.Index.ByTitles(ctx, core.KindMovie, []string{"dune"}, 0)
	if len(found) != 1 {
		t.Fatalf("stored %d", len(found))
	}
	if c, _ := m.Index.Cursor(ctx, 1); c != "c1" {
		t.Fatalf("cursor %q", c)
	}
	res, err := m.Search(ctx, core.Query{Kind: core.KindMovie, Text: "Arrival"})
	if err != nil || len(res) != 1 || res[0].Parsed.Title != "Arrival" {
		t.Fatalf("search %+v %v", res, err)
	}
}

func TestBackoffOnErrors(t *testing.T) {
	src := &fakeSource{fail: errors.New("down")}
	m, _ := setup(t, src)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	m.Start(ctx)
	time.Sleep(200 * time.Millisecond)
	st := m.Statuses()
	if len(st) != 1 || st[0].Failures < 2 || st[0].LastError == "" {
		t.Fatalf("status %+v", st)
	}
	src.mu.Lock()
	polls := src.polls
	src.mu.Unlock()
	if polls > 8 {
		t.Fatalf("backoff not applied: %d polls", polls)
	}
	if backoff(time.Minute, time.Hour, 3) != 4*time.Minute || backoff(time.Minute, time.Hour, 20) != time.Hour {
		t.Fatal("backoff curve")
	}
}

// backlogSource has three pages to read, then nothing new.
type backlogSource struct {
	fakeSource
	left int
}

func (b *backlogSource) Poll(ctx context.Context, cursor string) ([]core.Item, string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.polls++
	if b.left > 0 {
		b.left--
	}
	return nil, cursor, nil
}

func (b *backlogSource) HasMore() bool { b.mu.Lock(); defer b.mu.Unlock(); return b.left > 0 }

func TestBacklogPollsAgainSoonAndShowsPolling(t *testing.T) {
	old := BacklogPause
	BacklogPause = 20 * time.Millisecond
	defer func() { BacklogPause = old }()
	src := &backlogSource{left: 3}
	m, _ := setup(t, &src.fakeSource)
	m.Factories["fake"] = func(store.Component) (core.Source, error) { return src, nil }
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	m.Start(ctx)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if st := m.Statuses(); len(st) == 1 && !st[0].Polling && st[0].LastOK.After(time.Time{}) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	src.mu.Lock()
	polls := src.polls
	src.mu.Unlock()
	if polls != 3 {
		t.Fatalf("polls %d, want 3 (backlog then the interval)", polls)
	}
	if st := m.Statuses(); st[0].Polling || time.Until(st[0].NextPoll) < time.Minute {
		t.Fatalf("after the backlog: %+v", st[0])
	}
	m.PollNow(0)
	if st := m.Statuses(); !st[0].Polling {
		t.Fatal("PollNow does not show the source as polling")
	}
}

// pagedSource has 250 old items, served 100 per Backfill page, and a rate limit on the
// second page.
type pagedSource struct {
	fakeSource
	limited bool
	tokens  []string
}

func (s *pagedSource) Backfill(ctx context.Context, token string) ([]core.Item, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tokens = append(s.tokens, token)
	off, _ := strconv.Atoi(token)
	if off == 100 && !s.limited {
		s.limited = true
		return nil, token, &core.RetryAfterError{After: 10 * time.Millisecond, Err: errors.New("429")}
	}
	var out []core.Item
	for i := off; i < min(off+100, 250); i++ {
		out = append(out, core.Item{GUID: fmt.Sprintf("old-%d", i), Title: fmt.Sprintf("Old.Movie.%d.2001.1080p.WEB-DL-GRP", i), Ref: "magnet:?x"})
	}
	if off+100 >= 250 {
		return out, "", nil
	}
	return out, strconv.Itoa(off + 100), nil
}

func TestLoadAllPagesThroughTheBacklog(t *testing.T) {
	old := BacklogPause
	BacklogPause = time.Millisecond
	defer func() { BacklogPause = old }()
	src := &pagedSource{}
	m, _ := setup(t, &src.fakeSource)
	m.OnNew = nil
	m.Factories["fake"] = func(store.Component) (core.Source, error) { return src, nil }
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	m.Start(ctx)
	if st := m.Statuses(); !st[0].CanLoad {
		t.Fatal("a Backfiller can load all")
	}
	if err := m.LoadAll(ctx, 1); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(15 * time.Second) // slow under -race
	for time.Now().Before(deadline) && m.Statuses()[0].Loading {
		time.Sleep(5 * time.Millisecond)
	}
	st := m.Statuses()[0]
	if st.Loading || st.Loaded != 250 || st.LastError != "" {
		t.Fatalf("status %+v", st)
	}
	if n := m.Index.CountBySource(ctx)[1]; n != 250 {
		t.Fatalf("stored %d", n)
	}
	if v := m.App.Setting(ctx, backfillKey(1), ""); v != "" {
		t.Fatalf("progress left behind: %q", v)
	}
	src.mu.Lock()
	defer src.mu.Unlock()
	if strings.Join(src.tokens, ",") != ",100,100,200" {
		t.Fatalf("tokens %v", src.tokens)
	}
}

func TestLoadAllResumesAfterRestart(t *testing.T) {
	old := BacklogPause
	BacklogPause = time.Millisecond
	defer func() { BacklogPause = old }()
	src := &pagedSource{limited: true}
	m, _ := setup(t, &src.fakeSource)
	m.OnNew = nil
	m.Factories["fake"] = func(store.Component) (core.Source, error) { return src, nil }
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	m.App.SetSetting(ctx, backfillKey(1), "t:200")
	m.Start(ctx)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && m.Index.CountBySource(ctx)[1] < 50 {
		time.Sleep(5 * time.Millisecond)
	}
	src.mu.Lock()
	defer src.mu.Unlock()
	if len(src.tokens) == 0 || src.tokens[0] != "200" {
		t.Fatalf("did not resume: %v", src.tokens)
	}
}

// The debug mode keeps a few items of each read.
func TestDebugModeLimitsItems(t *testing.T) {
	src := &fakeSource{}
	for i := 0; i < 50; i++ {
		src.items = append(src.items, core.Item{GUID: fmt.Sprint("g", i), Title: fmt.Sprintf("Movie.%d.2021.1080p.WEB-DL-GRP", i), Ref: "magnet:?x"})
	}
	m, got := setup(t, src)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	m.App.SetSetting(ctx, store.SettingDebugLimit, "true")
	if err := m.Start(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case items := <-got:
		if len(items) != store.DebugItems {
			t.Fatalf("%d items in debug mode", len(items))
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no items announced")
	}
}

// A source's language applies to the releases whose names do not say theirs; a name that
// says another language or "multi" keeps it. Changing it parses what was indexed again.
func TestSourceLanguage(t *testing.T) {
	src := &fakeSource{items: []core.Item{
		{GUID: "g1", Title: "Dune.2021.1080p.WEB-DL-GRP", Ref: "magnet:?1", Category: 2000},
		{GUID: "g2", Title: "Arrival.2016.MULTi.1080p.WEB-DL-GRP", Ref: "magnet:?2", Category: 2000},
	}}
	m, got := setup(t, src)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	comp, _ := m.App.Component(ctx, store.TableSources, 1)
	comp.Config["language"] = "es"
	m.App.SaveComponent(ctx, store.TableSources, comp)
	if err := m.Start(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case items := <-got:
		langs := map[string]string{}
		for _, it := range items {
			langs[it.GUID] = it.Parsed.Lang
		}
		if langs["g1"] != "es" || langs["g2"] != "multi" {
			t.Fatalf("languages %v", langs)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no items")
	}
	// Changed to French: the items already indexed are parsed again with it.
	comp.Config["language"] = "fr"
	m.App.SaveComponent(ctx, store.TableSources, comp)
	if err := m.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		found, _ := m.Index.ByTitles(ctx, core.KindMovie, []string{"dune"}, 0)
		if len(found) == 1 && found[0].Parsed.Lang == "fr" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("not parsed again: %+v", found)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if p := SourceLanguage(core.Parsed{Lang: "fr"}, "es"); p.Lang != "fr" {
		t.Fatal("a language the name says is replaced")
	}
}
