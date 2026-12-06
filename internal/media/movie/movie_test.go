package movie

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/macklus/arrgo/internal/core"
)

func TestMatchAndFolder(t *testing.T) {
	h := Handler{}
	e := core.Entity{ID: 1, Kind: core.KindMovie, Title: "Dune: Part Two", Year: 2024, IDs: map[string]string{"tmdb": "693134"},
		Extra: map[string]string{"alt_titles": "Dune 2|Duna Parte Dos"}}
	for _, title := range []string{"Dune.Part.Two.2024.1080p.WEB-DL-GRP", "Duna Parte Dos 2024 1080p BluRay", "Dune.2.2025.720p.WEB"} {
		p, ok := h.Parse(title)
		if !ok || !h.Match(e, nil, p) {
			t.Errorf("%s should match (%+v)", title, p)
		}
	}
	p, _ := h.Parse("Dune.Part.Two.2021.1080p.WEB-DL")
	if h.Match(e, nil, p) {
		t.Error("a year three years off must not match")
	}
	if got := h.Folder(e); got != "Dune - Part Two (2024) {tmdb-693134}" {
		t.Errorf("folder %q", got)
	}
}

func TestPlan(t *testing.T) {
	dir := t.TempDir()
	big, sample := filepath.Join(dir, "Movie.mkv"), filepath.Join(dir, "sample.mkv")
	os.WriteFile(big, make([]byte, 1000), 0o644)
	os.WriteFile(sample, make([]byte, 10), 0o644)
	h := Handler{}
	if h.MediaFile(sample, 10) {
		t.Fatal("small samples are skipped")
	}
	e := core.Entity{ID: 3, Title: "Arrival", Year: 2016, IDs: map[string]string{"tmdb": "329865"}}
	pl, err := h.Plan(e, nil, nil, []string{big}, "WEBDL-1080p")
	if err != nil {
		t.Fatal(err)
	}
	if pl[0].Rel != "Arrival (2016) {tmdb-329865}/Arrival (2016) [WEBDL-1080p].mkv" || pl[0].EntityID != 3 {
		t.Fatalf("placement %+v", pl[0])
	}
	if _, err := h.Plan(e, nil, nil, nil, ""); err == nil {
		t.Fatal("no files must fail")
	}
}
