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
		{Label: "IMDb", Running: true, Since: now.Add(-10 * time.Minute), Fraction: 0.4, Stage: "Step 2 of 4: title.basics.tsv.gz", Items: 1500},
		{Label: "TVmaze", Running: true, Fraction: -1, Read: 2500},
	}
	var b strings.Builder
	if err := IndexingSection(cats, now).Render(context.Background(), &b); err != nil {
		t.Fatal(err)
	}
	html := b.String()
	for _, want := range []string{"Indexing 2 catalogs", "<strong>40%</strong> done · 60% left", `value="40"`,
		"Step 2 of 4: title.basics.tsv.gz", "about 15 min left", "1,500 titles indexed", "2,500 titles read", `hx-get="/ui/indexing"`} {
		if !strings.Contains(html, want) {
			t.Errorf("missing %q in %s", want, html)
		}
	}
	b.Reset()
	IndexingSection(nil, now).Render(context.Background(), &b)
	if strings.Contains(b.String(), "hx-get") {
		t.Fatal("nothing indexing: no refreshing")
	}
}
