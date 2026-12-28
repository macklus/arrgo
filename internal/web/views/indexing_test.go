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
		{Label: "IMDb", Running: true, Task: "indexing", Since: now.Add(-10 * time.Minute), Fraction: 0.4, Stage: "Step 2 of 4: title.basics.tsv.gz", Items: 1500},
		{Label: "TVmaze", Running: true, Fraction: -1, Read: 2500},
	}
	var b strings.Builder
	srcs := []SourceIndexing{{Name: "Movies channel", Loading: true, Loaded: 1234}, {Name: "Jackett"}}
	if err := IndexingSection(Indexing{Catalogs: cats, Sources: srcs, Now: now}).Render(context.Background(), &b); err != nil {
		t.Fatal(err)
	}
	html := b.String()
	for _, want := range []string{"Working on 2 catalogs, 2 sources", "IMDb <small>catalog · indexing</small>", "TVmaze <small>catalog · working</small>", "1,234 releases read", "Reading the newest releases", `href="/settings/sources"`, "<strong>40%</strong> done · 60% left", `value="40"`,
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

// The catalogs' backup table reloads itself while a catalog runs or uploads, so "Upload now"
// comes back on its own once a backup ends; during a backup it stays enabled.
func TestCatalogBackupTableRefreshes(t *testing.T) {
	p := Page{CSRF: "tok"}
	row := func(c Catalog) CatalogBackups {
		c.Provider, c.Label, c.LastSync = "imdb", "IMDb", time.Now()
		return CatalogBackups{GitHub: GitHubCatalogs{Connected: true}, Rows: []CatalogBackupRow{{Catalog: c}}}
	}
	var b strings.Builder
	CatalogBackupTable(p, row(Catalog{Running: true, Task: "backing up"})).Render(context.Background(), &b)
	if !strings.Contains(b.String(), `hx-select="#catalog-backup-table"`) || strings.Contains(b.String(), "disabled>Upload now") {
		t.Fatalf("during a backup: %s", b.String())
	}
	b.Reset()
	CatalogBackupTable(p, row(Catalog{Running: true, Task: "updating"})).Render(context.Background(), &b)
	if !strings.Contains(b.String(), "Available once it finishes updating") {
		t.Fatalf("during an update: %s", b.String())
	}
	b.Reset()
	CatalogBackupTable(p, row(Catalog{})).Render(context.Background(), &b)
	if strings.Contains(b.String(), "hx-get") {
		t.Fatal("an idle table keeps reloading")
	}
}

// A catalog that does not say its size shows how many titles it has read, its pace, or that
// it is starting: never a bare 0. Its panel shows the same bar.
func TestCatalogProgressWithoutTotal(t *testing.T) {
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	render := func(c Catalog) string {
		var b strings.Builder
		CatalogProgress(c, now, true).Render(context.Background(), &b)
		return b.String()
	}
	if h := render(Catalog{Label: "TVmaze", Running: true, Task: "indexing", Fraction: -1}); !strings.Contains(h, "Starting…") || strings.Contains(h, ">0 titles") {
		t.Fatalf("nothing read yet: %s", h)
	}
	if h := render(Catalog{Label: "TVmaze", Running: true, Task: "updating", Fraction: -1, Items: 80000}); !strings.Contains(h, "80,000 titles so far") {
		t.Fatalf("only the stored titles known: %s", h)
	}
	h := render(Catalog{Label: "TVmaze", Running: true, Task: "indexing", Fraction: -1, Read: 6000, Since: now.Add(-10 * time.Minute)})
	for _, want := range []string{"6,000 titles read", "about 600 a minute", "<progress aria-label"} {
		if !strings.Contains(h, want) {
			t.Fatalf("missing %q: %s", want, h)
		}
	}
	var b strings.Builder
	CatalogStatus(Page{}, Catalog{Provider: "tvmaze", Label: "TVmaze", Enabled: true, Running: true, Task: "indexing", Fraction: -1, Read: 6000, Since: now}).Render(context.Background(), &b)
	if !strings.Contains(b.String(), "6,000 titles read") || !strings.Contains(b.String(), "<progress") {
		t.Fatalf("panel: %s", b.String())
	}
}

// Backups page: a catalog never indexed with nothing to import gets no card and no buttons;
// an indexed one says whether its backups are current, and the upload button what it does.
func TestCatalogBackupCards(t *testing.T) {
	now := time.Now()
	cb := CatalogBackups{GitHub: GitHubCatalogs{Connected: true}, Rows: []CatalogBackupRow{
		{Catalog: Catalog{Provider: "imdb", Label: "IMDb", LastSync: now, Items: 10},
			Backups: []CatalogBackup{{Name: "old", At: now.Add(-time.Hour), LastSync: now.Add(-2 * time.Hour), Items: 9}}},
		{Catalog: Catalog{Provider: "tmdb", Label: "TMDB"}},
		{Catalog: Catalog{Provider: "musicbrainz", Label: "MusicBrainz", LastSync: now, Items: 5},
			Backups: []CatalogBackup{{Name: "new", At: now, LastSync: now, Items: 5}}},
	}}
	var b strings.Builder
	CatalogBackupTable(Page{CSRF: "x"}, cb).Render(context.Background(), &b)
	h := b.String()
	for _, want := range []string{"Not indexed, nothing to back up: TMDB.", "Older than the catalog", "Back up and upload", "Same as the catalog now", ">Upload now<"} {
		if !strings.Contains(h, want) {
			t.Fatalf("missing %q: %s", want, h)
		}
	}
	if strings.Contains(h, "/catalogs/tmdb") {
		t.Fatal("buttons for a catalog never indexed")
	}
}

// A run that read everything but is still saving says it is finishing, with a moving bar,
// not a frozen "100% done".
func TestCatalogProgressFinishing(t *testing.T) {
	var b strings.Builder
	CatalogProgress(Catalog{Label: "MusicBrainz", Running: true, Task: "updating", Fraction: 1, Stage: "release-group.tar.xz"}, time.Now(), true).Render(context.Background(), &b)
	h := b.String()
	if !strings.Contains(h, "Downloaded · finishing") || strings.Contains(h, "100%") || strings.Contains(h, `value="100"`) {
		t.Fatalf("finishing: %s", h)
	}
	b.Reset()
	CatalogProgress(Catalog{Label: "MusicBrainz", Running: true, Task: "updating", Fraction: 1, Step: "Removing the titles the provider no longer has"}, time.Now(), true).Render(context.Background(), &b)
	if !strings.Contains(b.String(), "Now: removing the titles the provider no longer has…") {
		t.Fatalf("finishing step: %s", b.String())
	}
	b.Reset()
	CatalogProgress(Catalog{Label: "MusicBrainz", Running: true, Task: "backing up", Fraction: 1, Phase: "Backing up: compressing 4 MiB of 4 MiB"}, time.Now(), true).Render(context.Background(), &b)
	if strings.Contains(b.String(), "finishing") {
		t.Fatal("a backup with its own phase is not finishing")
	}
}
