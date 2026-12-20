package game

import (
	"path/filepath"
	"testing"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/media/parse"
)

func TestMatchByPlatform(t *testing.T) {
	h := Handler{}
	e := core.Entity{Kind: core.KindGame, Title: "God of War", Year: 2018, Extra: map[string]string{"platform": "ps4"}}
	for raw, want := range map[string]bool{
		"God.of.War.PS4-DUPLEX":          true,
		"God.of.War-RUNE":                false, // a PC release
		"God of War (USA) (PS2)":         false,
		"God.of.War.Ragnarok.PS4-DUPLEX": false,
	} {
		p, _ := parse.Game(raw)
		if got := h.Match(e, nil, p); got != want {
			t.Errorf("%s: %v, want %v (%+v)", raw, got, want, p)
		}
	}
	if q := h.Query(e, nil); q.Platform != "ps4" || q.Text != "God of War" {
		t.Errorf("query: %+v", q)
	}
}

// A PC release keeps its folders; junk is left out; the folder is "Platform/Title (Year)".
func TestPlanKeepsTheRelease(t *testing.T) {
	h := Handler{}
	e := core.Entity{ID: 7, Kind: core.KindGame, Title: "Hades", Year: 2020, Extra: map[string]string{"platform": "pc"}}
	dl := "/dl/Hades-GOG"
	files := []string{dl + "/setup_hades.exe", dl + "/setup_hades-1.bin", dl + "/Hades.nfo", dl + "/redist/vcredist.exe"}
	got, err := h.Plan(e, nil, nil, files, parse.GameDRMFree)
	if err != nil || len(got) != 3 {
		t.Fatalf("%v %+v", err, got)
	}
	want := map[string]bool{"PC/Hades (2020)/setup_hades.exe": true, "PC/Hades (2020)/setup_hades-1.bin": true, "PC/Hades (2020)/redist/vcredist.exe": true}
	for _, p := range got {
		if !want[filepath.ToSlash(p.Rel)] || p.Quality != parse.GameDRMFree || p.EntityID != 7 {
			t.Errorf("placement %+v", p)
		}
	}
}

// A ROM matching a DAT is imported as Verified.
func TestPlanVerified(t *testing.T) {
	h := Handler{Verify: func(pl string, files []string) bool { return pl == "snes" && len(files) == 1 }}
	e := core.Entity{Kind: core.KindGame, Title: "Super Mario World", Year: 1990, Extra: map[string]string{"platform": "snes"}}
	got, err := h.Plan(e, nil, nil, []string{"/dl/Super Mario World (USA).sfc"}, "")
	if err != nil || len(got) != 1 || got[0].Quality != parse.GameVerified ||
		filepath.ToSlash(got[0].Rel) != "Super Nintendo/Super Mario World (1990)/Super Mario World (USA).sfc" {
		t.Fatalf("%v %+v", err, got)
	}
}

func TestParsePath(t *testing.T) {
	p, ok := Handler{}.ParsePath("Super Nintendo/Super Mario World (1990)/Super Mario World (USA).sfc")
	if !ok || p.Platform != "snes" || p.Title != "Super Mario World" || p.Year != 1990 || p.Quality != parse.GameImage {
		t.Fatalf("%+v", p)
	}
	h := Handler{}
	if f := h.Folder(core.Entity{Title: "Doom", Extra: map[string]string{}}); f != "Other platforms/Doom" {
		t.Fatalf("folder without platform: %q", f)
	}
}
