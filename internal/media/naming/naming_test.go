package naming

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/macklus/arrgo/internal/core"
)

func spec(t *testing.T, k core.MediaKind) Spec {
	s, ok := For(k)
	if !ok {
		t.Fatalf("no spec for %s", k)
	}
	return s
}

func TestPreview(t *testing.T) {
	for _, c := range []struct {
		kind          core.MediaKind
		pattern, root string
		want          string
	}{
		{core.KindMovie, "", "/data/media/movies/", "/data/media/movies/Dune - Part Two (2024) {tmdb-693134}/Dune - Part Two (2024) [WEBDL-1080p].mkv"},
		{core.KindMovie, "{year}/{title}", "/m", "/m/2024/Dune - Part Two.mkv"},
		{core.KindMovie, "{collection}/{title} ({year})/{title}", "/m", "/m/Dune Collection/Dune - Part Two (2024)/Dune - Part Two.mkv"},
		{core.KindTV, "", "/tv", "/tv/The Office (2005)/Season 02/The Office - S02E05 - Halloween.mkv"},
		{core.KindTV, "{title} ({year}) {id_tag}/{season_folder}/{title} - {episode_code} - {episode_title} [{quality}]", "/tv", "/tv/The Office (2005) {tvdb-73244}/Season 02/The Office - S02E05 - Halloween [HDTV-720p].mkv"},
		{core.KindTV, "{title}/Season {season:0}/{episode:000}", "/tv", "/tv/The Office/Season 2/005.mkv"},
		{core.KindTV, "{title}/Season {season}/{episode:00} - {episode_title}", "/tv", "/tv/The Office/Season 02/05 - Halloween.mkv"},
		{core.KindTV, "{title}/S{season:00}/{episode:000} {episode_title}", "/tv", "/tv/The Office/S02/005 Halloween.mkv"},
		{core.KindBook, "", "/b", "/b/Brandon Sanderson/The Final Empire (2006)/The Final Empire.epub"},
		{core.KindBook, "{author}/{series}/{title}", "/b", "/b/Brandon Sanderson/Mistborn/The Final Empire.epub"},
		{core.KindMusic, "", "/a", "/a/Daft Punk/Discovery (2001)/01 - One More Time.flac"},
		{core.KindGame, "", "", "/data/media/game/Nintendo Switch/Hollow Knight (2017)/Hollow Knight.nsp"},
	} {
		s := spec(t, c.kind)
		if err := s.Validate(c.pattern); err != nil {
			t.Errorf("%s %q: %v", c.kind, c.pattern, err)
		}
		if got := s.Preview(c.pattern, c.root); got != c.want {
			t.Errorf("%s %q:\n got %s\nwant %s", c.kind, c.pattern, got, c.want)
		}
	}
}

func TestEmptyValues(t *testing.T) {
	book := spec(t, core.KindBook)
	e := core.Entity{Title: "Elantris", Extra: map[string]string{}}
	p := "{author}/{series}/{title} ({year})"
	if got := book.Folder(p, book.Values(e, nil, "")); got != "Unknown Author" {
		t.Fatalf("folder without series: %q", got)
	}
	if got := book.Inside(p, book.Values(e, nil, "")); got != "Elantris" {
		t.Fatalf("file without year: %q", got)
	}
	tv := spec(t, core.KindTV)
	series := core.Entity{Title: "Show", Year: 2019}
	eps := []core.Entity{{Season: 1, Episode: 1, Title: "One"}, {Season: 1, Episode: 2, Title: "Two"}}
	if got := tv.Inside("", tv.Values(series, eps, "")); got != "Season 01/Show - S01E01-E02" {
		t.Fatalf("multi-episode file without quality: %q", got)
	}
	if got := tv.Folder("", tv.Values(series, nil, "")); got != "Show (2019)" {
		t.Fatalf("series without ids: %q", got)
	}
	// {episode_code} keeps the date of daily shows and the absolute number of anime.
	code := "{season_folder}/{title} - {episode_code} - {episode_title}"
	daily := core.Entity{Title: "News", Extra: map[string]string{"series_type": "daily"}}
	if got := tv.Inside(code, tv.Values(daily, []core.Entity{{Season: 2024, Episode: 15, Extra: map[string]string{"air_date": "2024-01-15"}}}, "")); got != "Season 2024/News - 2024-01-15" {
		t.Fatalf("daily: %q", got)
	}
	anime := core.Entity{Title: "Anime", Extra: map[string]string{"series_type": "anime"}}
	if got := tv.Inside(code, tv.Values(anime, []core.Entity{{Season: 1, Episode: 3, Title: "Three", Extra: map[string]string{"absolute": "3"}}}, "")); got != "Season 01/Anime - S01E03 - 003 - Three" {
		t.Fatalf("anime: %q", got)
	}
	// A file name left empty takes the default one.
	m0 := spec(t, core.KindMovie)
	if got := m0.Inside("{title}/{original_title}", m0.Values(core.Entity{Title: "Dune", Year: 2021}, nil, "")); got != "Dune (2021)" {
		t.Fatalf("empty file name: %q", got)
	}
	// Values never add folders.
	m := spec(t, core.KindMovie)
	if got := m.Folder("{title}/{title}", m.Values(core.Entity{Title: "AC/DC: Live"}, nil, "")); got != "ACDC - Live" {
		t.Fatalf("slash in a title: %q", got)
	}
}

func TestValidate(t *testing.T) {
	for _, c := range []struct {
		kind    core.MediaKind
		pattern string
		want    string
	}{
		{core.KindMovie, "{year}/{titel}", "unknown variable {titel}"},
		{core.KindMovie, "{year}/{title", "braces"},
		{core.KindMovie, "{title}", "in a folder"},
		{core.KindMovie, "{year}/{quality}", "no two movies"},
		{core.KindMovie, "../{title}/{title}", ".."},
		{core.KindMovie, "{title:00}/{title}", "not a number"},
		{core.KindTV, "{title}/{episode_title}", "no two episodes"},
		{core.KindTV, "{title}/{episode_code}/{episode_code}", "names a folder after the file"},
		{core.KindTV, "{season_folder}/{title}/{episode_code}", "after the season folder"},
		{core.KindMusic, "{artist}", "{album}"},
	} {
		err := spec(t, c.kind).Validate(c.pattern)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s %q: %v, want %q", c.kind, c.pattern, err, c.want)
		}
	}
	for _, k := range Kinds {
		s := spec(t, k)
		if err := s.Validate(s.Default); err != nil {
			t.Errorf("default of %s: %v", k, err)
		}
		if err := s.Validate("  "); err != nil {
			t.Errorf("empty pattern of %s: %v", k, err)
		}
	}
}

func TestFolderDepthAndParse(t *testing.T) {
	m, tv, book := spec(t, core.KindMovie), spec(t, core.KindTV), spec(t, core.KindBook)
	for _, c := range []struct {
		s       Spec
		pattern string
		depth   int
	}{
		{m, "", 1}, {m, "{year}/{title}", 1}, {m, "{collection}/{title} ({year})/{title}", 2},
		{tv, "", 1}, {tv, "{title}/Season {season}/{episode_code}", 1},
		{book, "", 2}, {book, "{author}/{series}/{title}", 2},
	} {
		if d := c.s.FolderDepth(c.pattern); d != c.depth {
			t.Errorf("%s %q: depth %d, want %d", c.s.Kind, c.pattern, d, c.depth)
		}
	}
	v, ok := m.Parse("{year}/{title}", "2021/Dune")
	if !ok || v["year"] != "2021" {
		t.Fatalf("parse movie: %v %v", v, ok)
	}
	if _, ok := m.Parse("{year}/{title}", "Dune (2021)/Dune"); ok {
		t.Fatal("a year folder must be a number")
	}
	v, ok = book.Parse("{author}/{series}/{title}", "Brandon Sanderson/Mistborn/The Final Empire")
	if !ok || v["author"] != "Brandon Sanderson" || v["series"] != "Mistborn" {
		t.Fatalf("parse book: %v %v", v, ok)
	}
	v, ok = tv.Parse("{title} ({year})/S{season:00}/{episode_code}", "The Office (2005)/S02/S02E05")
	if !ok || v["title"] != "The Office" || v["year"] != "2005" || v["season"] != "02" {
		t.Fatalf("parse tv: %v %v", v, ok)
	}
	music := spec(t, core.KindMusic)
	if v, ok := music.Parse("", "Daft Punk/Discovery (2001)/01 - One More Time"); !ok || v["album"] != "Discovery" || v["artist"] != "Daft Punk" {
		t.Fatalf("parse music: %v %v", v, ok)
	}
}

// Long names are shortened (the episode title first) so every folder and file name fits the
// file system, without splitting a character.
func TestLongNamesFit(t *testing.T) {
	s, _ := For(core.KindTV)
	v := Values{"title": "Show", "year": "2020", "season": "1", "episode": "2",
		"episode_title": strings.Repeat("Ünïcode words ", 20), "quality": "WEBDL-1080p"}
	got := s.Inside("{title} - S{season:00}E{episode:00} - {episode_title} [{quality}]", v)
	if len(got) > MaxSegment || !utf8.ValidString(got) || !strings.HasPrefix(got, "Show - S01E02 - Ünïcode") || !strings.HasSuffix(got, "[WEBDL-1080p]") {
		t.Fatalf("%d bytes: %q", len(got), got)
	}
	if short := s.Inside("{title} - S{season:00}E{episode:00}", v); short != "Show - S01E02" {
		t.Fatalf("short name changed: %q", short)
	}
}
