package parse

import (
	"slices"
	"testing"

	"github.com/macklus/arrgo/internal/core"
)

// Names as Spanish and Latin trackers and Telegram channels post them.
func TestNamesFromChannels(t *testing.T) {
	for _, c := range []struct {
		in      string
		kind    core.MediaKind
		title   string
		alt     string
		year    int
		se, ep  int
		quality string
	}{
		{"Animales (Animals) (2026)", core.KindMovie, "Animales", "Animals", 2026, 0, 0, ""},
		{"El arca / The Ark (2023)", core.KindMovie, "El arca", "The Ark", 2023, 0, 0, ""},
		{"El Arca", core.KindMovie, "El Arca", "", 0, 0, 0, ""},
		{"Amsterdamned II", core.KindMovie, "Amsterdamned II", "", 0, 0, 0, ""},
		{"Pioneras.by xusman", core.KindMovie, "Pioneras", "", 0, 0, 0, ""},
		{"Dulce sabor a muerte ( 2026) [1080P][Dual-Audio latino", core.KindMovie, "Dulce sabor a muerte", "", 2026, 0, 0, "HDTV-1080p"},
		{"En directo Web-dl 4K DV HDR (2026)", core.KindMovie, "En directo", "", 2026, 0, 0, "WEBDL-2160p"},
		{"Matchbox la pelicula WEBDL 4K DV HDR (2026)", core.KindMovie, "Matchbox la pelicula", "", 2026, 0, 0, "WEBDL-2160p"},
		{"ElCastillo1x64KUHD", core.KindTV, "El Castillo", "", 0, 1, 6, "HDTV-2160p"},
		{"ElCastillo1x44KUHD", core.KindTV, "El Castillo", "", 0, 1, 4, "HDTV-2160p"},
	} {
		p, ok := Guess(c.in, 0)
		alt := ""
		if len(p.AltTitles) > 0 {
			alt = p.AltTitles[0]
		}
		if !ok || p.Kind != c.kind || p.Title != c.title || alt != c.alt || p.Year != c.year || p.Season != c.se || p.Episode != c.ep ||
			c.quality != "" && p.Quality != c.quality {
			t.Errorf("%q: got %+v (%v)", c.in, p, ok)
		}
	}
	if p, _ := Guess("Dulce sabor a muerte ( 2026) [1080P][Dual-Audio latino", 0); p.Group != "" || p.Lang != "multi" {
		t.Errorf("Dual-Audio is not a group: %+v", p)
	}
	// Normal names are left alone.
	for _, in := range []string{"Stand by Me 1986 1080p BluRay x264-GRP", "Dune.Part.Two.2024.1080p.WEB-DL.H.264-FLUX", "The.Office.US.S01E01.720p"} {
		p, ok := Guess(in, 0)
		if !ok || slices.Contains([]string{"", "Stand", "Dune"}, p.Title) {
			t.Errorf("%q: %+v", in, p)
		}
	}
}
