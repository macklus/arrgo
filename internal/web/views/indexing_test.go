package views

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestIndexingSection(t *testing.T) {
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	cats := []Catalog{
		{Label: "IMDb", Running: true, Task: "backing up", Since: now.Add(-10 * time.Minute), Fraction: 0.4, Stage: "Step 2 of 4: title.basics.tsv.gz", Items: 1500},
		{Label: "TVmaze", Running: true, Fraction: -1, Read: 2500},
	}
	var b strings.Builder
	srcs := []SourceIndexing{{Name: "Movies channel", Loading: true, Loaded: 1234}, {Name: "Jackett"}}
	if err := IndexingSection(Indexing{Catalogs: cats, Sources: srcs, Now: now}).Render(context.Background(), &b); err != nil {
		t.Fatal(err)
	}
	html := b.String()
	for _, want := range []string{"Working on 2 catalogs, 2 sources", "IMDb <small>catalog · backing up</small>", "TVmaze <small>catalog · working</small>", "1,234 releases read", "Reading the newest releases", `href="/settings/sources"`, "<strong>40%</strong> done · 60% left", `value="40"`,
		"Step 2 of 4: title.basics.tsv.gz", "about 15 min left", "1,500 titles indexed", "2,500 titles read", `hx-get="/ui/indexing"`} {
		if !strings.Contains(html, want) {
			t.Errorf("missing %q in %s", want, html)
		}
	}
	b.Reset()
	IndexingSection(Indexing{Now: now}).Render(context.Background(), &b)
	if strings.Contains(b.String(), "hx-get") {
		t.Fatal("nothing indexing: no refreshing")
	}

	// Catalogs waiting for their turn: one line under the running one, no bar of their own.
	b.Reset()
	IndexingSection(Indexing{Catalogs: cats[:1], Next: []string{"TVmaze", "Trakt"}, Now: now}).Render(context.Background(), &b)
	html = b.String()
	for _, want := range []string{"Working on 3 catalogs", "<strong>Next:</strong> TVmaze, Trakt"} {
		if !strings.Contains(html, want) {
			t.Errorf("missing %q in %s", want, html)
		}
	}
	if n := strings.Count(html, "<progress"); n != 1 {
		t.Errorf("%d bars, want only the running catalog's", n)
	}
}

// A catalog's panel offers Skip while it indexes or updates, and says it was skipped after.
func TestCatalogStatusSkip(t *testing.T) {
	p := Page{CSRF: "tok"}
	var b strings.Builder
	CatalogStatus(p, Catalog{Provider: "imdb", Label: "IMDb", Running: true, Task: "indexing", Enabled: true}).Render(context.Background(), &b)
	if !strings.Contains(b.String(), `action="/settings/providers/imdb/skip"`) || !strings.Contains(b.String(), `value="tok"`) {
		t.Fatalf("running: %s", b.String())
	}
	b.Reset()
	CatalogStatus(p, Catalog{Provider: "imdb", Label: "IMDb", Running: true, Task: "backing up", Enabled: true}).Render(context.Background(), &b)
	if strings.Contains(b.String(), "/skip") {
		t.Fatal("Skip offered on a backup")
	}
	b.Reset()
	CatalogStatus(p, Catalog{Provider: "imdb", Label: "IMDb", Enabled: true, Skipped: time.Now()}).Render(context.Background(), &b)
	if !strings.Contains(b.String(), "You skipped its indexing") || !strings.Contains(b.String(), "Start first indexing") {
		t.Fatalf("skipped: %s", b.String())
	}
}
