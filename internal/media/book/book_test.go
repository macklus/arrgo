package book

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/macklus/arrgo/internal/core"
)

func dune() core.Entity {
	return core.Entity{ID: 9, Kind: core.KindBook, Title: "Dune", Year: 1965, Extra: map[string]string{"author": "Frank Herbert"}}
}

func TestMatchAndPlan(t *testing.T) {
	h := Handler{}
	for title, want := range map[string]bool{
		"Frank Herbert - Dune (1965) [epub]":  true,
		"Herbert, Frank - Dune (1965) [epub]": false,
		"Brian Herbert - Dune (1965) [epub]":  false,
		"Frank Herbert - Dune Messiah [epub]": false,
	} {
		p, _ := h.Parse(title)
		if got := h.Match(dune(), nil, p); got != want {
			t.Errorf("%s: %v (%+v)", title, got, p)
		}
	}
	dir := t.TempDir()
	var files []string
	for _, n := range []string{"Dune.pdf", "Dune.epub", "Dune.mobi", "cover.jpg"} {
		f := filepath.Join(dir, n)
		os.WriteFile(f, []byte(n), 0o644)
		files = append(files, f)
	}
	pl, err := h.Plan(dune(), nil, nil, files, "")
	if err != nil || len(pl) != 1 || pl[0].Rel != "Frank Herbert/Dune (1965)/Dune.epub" || pl[0].Quality != "epub" {
		t.Fatalf("%+v %v", pl, err)
	}
	p, ok := h.ParsePath("Frank Herbert/Dune (1965)/Dune.mobi")
	if !ok || p.Author != "Frank Herbert" || p.Title != "Dune" || p.Quality != "mobi" {
		t.Fatalf("%+v", p)
	}
}
