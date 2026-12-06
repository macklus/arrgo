package music

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/macklus/arrgo/internal/core"
)

func album() core.Entity {
	return core.Entity{ID: 7, Kind: core.KindMusic, Title: "OK Computer", Year: 1997, Extra: map[string]string{"artist": "Radiohead"}}
}

func TestMatch(t *testing.T) {
	h := Handler{}
	for title, want := range map[string]bool{
		"Radiohead - OK Computer (1997) [FLAC]":    true,
		"Radiohead-OK_Computer-1997-FLAC-GRP":      true,
		"Coldplay - OK Computer (1997) [FLAC]":     false,
		"Radiohead - Kid A (2000) [FLAC]":          false,
		"Radiohead - OK Computer (2017) [MP3 320]": false,
	} {
		p, _ := h.Parse(title)
		if got := h.Match(album(), nil, p); got != want {
			t.Errorf("%s: %v (%+v)", title, got, p)
		}
	}
}

func TestPlanAndParsePath(t *testing.T) {
	dir := t.TempDir()
	var files []string
	for _, n := range []string{"CD1/01 - Airbag.flac", "CD2/01 - Lucky.flac", "cover.jpg", "rip.log"} {
		f := filepath.Join(dir, n)
		os.MkdirAll(filepath.Dir(f), 0o755)
		os.WriteFile(f, []byte(n), 0o644)
		files = append(files, f)
	}
	pl, err := Handler{}.Plan(album(), nil, nil, files, "FLAC")
	if err != nil || len(pl) != 2 {
		t.Fatalf("%+v %v", pl, err)
	}
	if pl[0].Rel != "Radiohead/OK Computer (1997)/Disc 1 - 01 - Airbag.flac" || pl[1].Rel != "Radiohead/OK Computer (1997)/Disc 2 - 01 - Lucky.flac" {
		t.Fatalf("rels %s %s", pl[0].Rel, pl[1].Rel)
	}
	p, ok := Handler{}.ParsePath("Radiohead/OK Computer (1997)/01 - Airbag.flac")
	if !ok || p.Artist != "Radiohead" || p.Title != "OK Computer" || p.Year != 1997 || p.Quality != "FLAC" {
		t.Fatalf("%+v", p)
	}
	if core.FolderDepth(Handler{}) != 2 {
		t.Fatal("albums live two levels deep")
	}
}
