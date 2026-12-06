package tv

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/macklus/arrgo/internal/core"
)

func series(typ string) core.Entity {
	return core.Entity{ID: 1, Kind: core.KindTV, Title: "The Expanse", Year: 2015, IDs: map[string]string{"tvdb": "280619"},
		Extra: map[string]string{"series_type": typ}}
}

func ep(id int64, s, e int, extra map[string]string) core.Entity {
	if extra == nil {
		extra = map[string]string{}
	}
	return core.Entity{ID: id, Kind: core.KindTV, ParentID: 1, Season: s, Episode: e, Title: "Episode " + string(rune('A'+e)), Extra: extra}
}

func TestMatch(t *testing.T) {
	h := Handler{}
	s := series("standard")
	e2 := ep(12, 1, 2, nil)
	for title, want := range map[string]bool{
		"The.Expanse.S01E02.1080p.WEB-DL-GRP":      true,
		"The.Expanse.S01E01E02.720p.HDTV":          true,
		"The Expanse S01 Complete 1080p BluRay":    true,
		"The.Expanse.S01E03.1080p.WEB-DL":          false,
		"The.Expanse.S02.1080p.WEB-DL":             false,
		"Other.Show.S01E02.1080p.WEB-DL":           false,
		"The.Expanse.2015.S01E02.1080p.WEB-DL-GRP": true,
	} {
		p, _ := h.Parse(title)
		if got := h.Match(e2, &s, p); got != want {
			t.Errorf("%s: %v", title, got)
		}
	}
	daily := series("daily")
	de := ep(20, 2024, 15, map[string]string{"air_date": "2024-01-15"})
	p, _ := h.Parse("The.Expanse.2024.01.15.720p.WEB")
	if !h.Match(de, &daily, p) {
		t.Error("daily by air date")
	}
	anime := series("anime")
	ae := ep(30, 1, 5, map[string]string{"absolute": "5"})
	p, _ = h.Parse("[SubsPlease] The Expanse - 05 (1080p).mkv")
	if !h.Match(ae, &anime, p) {
		t.Error("anime by absolute number")
	}
}

func TestPlanSeasonPack(t *testing.T) {
	dir := t.TempDir()
	var files []string
	for _, n := range []string{"The.Expanse.S01E01.1080p.WEB-DL-GRP.mkv", "The.Expanse.S01E02E03.1080p.WEB-DL-GRP.mkv", "sample.mkv", "The.Expanse.S01E09.1080p.WEB-DL-GRP.mkv"} {
		f := filepath.Join(dir, n)
		os.WriteFile(f, []byte(n), 0o644)
		files = append(files, f)
	}
	s := series("standard")
	sib := []core.Entity{ep(11, 1, 1, nil), ep(12, 1, 2, nil), ep(13, 1, 3, nil), ep(14, 1, 4, nil)}
	pl, err := Handler{}.Plan(sib[0], &s, sib, files, "WEBDL-1080p")
	if err != nil {
		t.Fatal(err)
	}
	if len(pl) != 3 {
		t.Fatalf("placements %+v", pl)
	}
	if pl[0].Rel != "The Expanse (2015) {tvdb-280619}/Season 01/The Expanse - S01E01 - Episode B [WEBDL-1080p].mkv" {
		t.Errorf("rel %s", pl[0].Rel)
	}
	if pl[1].Rel != pl[2].Rel || pl[1].EntityID != 12 || pl[2].EntityID != 13 || filepath.Base(pl[1].Rel) != "The Expanse - S01E02-E03 [WEBDL-1080p].mkv" {
		t.Errorf("multi-episode %+v %+v", pl[1], pl[2])
	}
	if _, err := (Handler{}).Plan(sib[3], &s, sib, files, ""); err == nil {
		t.Error("E04 is not in the download")
	}
}

func TestFileNames(t *testing.T) {
	d := series("daily")
	if n := EpisodeFileName(d, []core.Entity{ep(1, 2024, 15, map[string]string{"air_date": "2024-01-15"})}, ""); n != "The Expanse - 2024-01-15 - Episode P" {
		t.Errorf("daily %q", n)
	}
	a := series("anime")
	if n := EpisodeFileName(a, []core.Entity{ep(1, 1, 5, map[string]string{"absolute": "5"})}, "WEBDL-1080p"); n != "The Expanse - S01E05 - 005 - Episode F [WEBDL-1080p]" {
		t.Errorf("anime %q", n)
	}
}

func TestParsePath(t *testing.T) {
	p, ok := Handler{}.ParsePath("The Expanse (2015) {tvdb-280619}/Season 01/The Expanse - S01E02 - Title [WEBDL-1080p].mkv")
	if !ok || p.Title != "The Expanse" || p.Year != 2015 || p.Season != 1 || p.Episode != 2 || p.Quality != "WEBDL-1080p" {
		t.Fatalf("%+v", p)
	}
	if got := (Handler{}).Folder(series("")); got != "The Expanse (2015) {tvdb-280619}" {
		t.Fatalf("folder %q", got)
	}
}

// Packs whose files only carry the episode number take the season from their folder.
func TestPlanSeasonFromFolder(t *testing.T) {
	s := series("standard")
	sib := []core.Entity{ep(21, 2, 1, nil), ep(22, 2, 2, nil)}
	files := []string{"/data/downloads/torrent/The.Expanse.S02.1080p/E01.mkv", "/data/downloads/torrent/The.Expanse.S02.1080p/Capitulo 2.mkv"}
	pl, err := Handler{}.Plan(sib[1], &s, sib, files, "WEBDL-1080p")
	if err != nil || len(pl) != 2 || pl[0].EntityID != 21 || pl[1].EntityID != 22 {
		t.Fatalf("%+v %v", pl, err)
	}
}
