package parse

import (
	"github.com/macklus/arrgo/internal/core"

	"slices"
	"testing"
)

func TestMovie(t *testing.T) {
	cases := []struct {
		in                    string
		title                 string
		year                  int
		quality, codec, group string
		proper                bool
	}{
		{"Dune.Part.Two.2024.1080p.WEB-DL.DDP5.1.Atmos.H.264-FLUX", "Dune Part Two", 2024, "WEBDL-1080p", "x264", "FLUX", false},
		{"Dune (2021) [2160p] [BluRay] [x265]", "Dune", 2021, "Bluray-2160p", "x265", "", false},
		{"The.Matrix.1999.REMUX.1080p.BluRay.AVC-GRP", "The Matrix", 1999, "Remux-1080p", "x264", "GRP", false},
		{"2001.A.Space.Odyssey.1968.720p.BluRay.x264-AMIABLE", "2001 A Space Odyssey", 1968, "Bluray-720p", "x264", "AMIABLE", false},
		{"Blade.Runner.2049.2017.PROPER.1080p.WEBRip.x265-RARBG", "Blade Runner 2049", 2017, "WEBRip-1080p", "x265", "RARBG", true},
		{"Some.Movie.2023.HDCAM.x264-NOGRP", "Some Movie", 2023, "CAM", "x264", "NOGRP", false},
		{"Old Movie 1985 DVDRip XviD", "Old Movie", 1985, "DVD", "xvid", "", false},
		{"Arrival.2016.mkv", "Arrival", 2016, "", "", "", false},
	}
	for _, c := range cases {
		p, ok := Movie(c.in)
		if !ok {
			t.Errorf("%s: not parsed", c.in)
			continue
		}
		if p.Title != c.title || p.Year != c.year || p.Quality != c.quality || p.Codec != c.codec || p.Group != c.group || p.Proper != c.proper {
			t.Errorf("%s:\n got %q %d %q %q %q %v\nwant %q %d %q %q %q %v", c.in, p.Title, p.Year, p.Quality, p.Codec, p.Group, p.Proper,
				c.title, c.year, c.quality, c.codec, c.group, c.proper)
		}
	}
	if _, ok := Movie("2019"); ok {
		t.Error("a bare year is not a movie")
	}
}

func TestLanguage(t *testing.T) {
	for in, want := range map[string]string{
		"Movie.2020.1080p.WEB-DL.MULTi.x264": "multi",
		"Movie 2020 1080p Castellano":        "es",
		"Movie.2020.TRUEFRENCH.720p":         "fr",
		"Movie.2020.1080p":                   "en",
	} {
		if got := Language(Clean(in)); got != want {
			t.Errorf("%s: %s, want %s", in, got, want)
		}
	}
}

func TestTV(t *testing.T) {
	cases := []struct {
		in       string
		title    string
		season   int
		episodes []int
		full     bool
		air      string
		abs      int
		quality  string
	}{
		{"The.Expanse.S02E05.1080p.WEB-DL.x264-GRP", "The Expanse", 2, []int{5}, false, "", 0, "WEBDL-1080p"},
		{"Show.Name.S01E01E02.720p.HDTV", "Show Name", 1, []int{1, 2}, false, "", 0, "HDTV-720p"},
		{"Show Name S01E01-E03 1080p WEBRip", "Show Name", 1, []int{1, 2, 3}, false, "", 0, "WEBRip-1080p"},
		{"Show.Name.3x07.HDTV", "Show Name", 3, []int{7}, false, "", 0, "SDTV"},
		{"Show.Name.S03.COMPLETE.1080p.BluRay.x264-GRP", "Show Name", 3, nil, true, "", 0, "Bluray-1080p"},
		{"Show Name Season 2 720p WEB-DL", "Show Name", 2, nil, true, "", 0, "WEBDL-720p"},
		{"The.Daily.Show.2024.01.15.720p.WEB", "The Daily Show", 0, nil, false, "2024-01-15", 0, "WEBDL-720p"},
		{"[SubsPlease] Frieren - 05 (1080p) [ABCD1234].mkv", "Frieren", 0, nil, false, "", 5, "WEBDL-1080p"},
		{"Doctor.Who.2005.S01E01.720p.BluRay", "Doctor Who", 1, []int{1}, false, "", 0, "Bluray-720p"},
	}
	for _, c := range cases {
		p, ok := TV(c.in)
		if !ok {
			t.Errorf("%s: not parsed", c.in)
			continue
		}
		if p.Title != c.title || p.Season != c.season || !slices.Equal(p.Episodes, c.episodes) || p.FullSeason != c.full ||
			p.AirDate != c.air || p.Absolute != c.abs || p.Quality != c.quality {
			t.Errorf("%s:\n got %q s%d %v full=%v %q abs=%d %q", c.in, p.Title, p.Season, p.Episodes, p.FullSeason, p.AirDate, p.Absolute, p.Quality)
		}
	}
	if p, _ := TV("Doctor.Who.2005.S01E01.720p"); p.Year != 2005 {
		t.Errorf("year in a series title: %+v", p)
	}
	if _, ok := TV("Dune.2021.1080p.WEB-DL"); ok {
		t.Error("a movie is not an episode")
	}
}

func TestMusic(t *testing.T) {
	cases := []struct {
		in, artist, album string
		year              int
		quality           string
	}{
		{"Radiohead - OK Computer (1997) [FLAC 24bit]", "Radiohead", "OK Computer", 1997, "FLAC-24bit"},
		{"Daft Punk - Discovery (2001) FLAC", "Daft Punk", "Discovery", 2001, "FLAC"},
		{"Artist_Name-Album_Title-2020-MP3-320-GRP", "Artist Name", "Album Title", 2020, "MP3-320"},
		{"Some Band - Live Album - 2019 - MP3 V2", "Some Band", "Live Album", 2019, "MP3-192"},
	}
	for _, c := range cases {
		p, ok := Music(c.in)
		if !ok || p.Artist != c.artist || p.Title != c.album || p.Year != c.year || p.Quality != c.quality {
			t.Errorf("%s: got %q %q %d %q (%v)", c.in, p.Artist, p.Title, p.Year, p.Quality, ok)
		}
	}
}

func TestBook(t *testing.T) {
	cases := []struct {
		in, author, title string
		year              int
		quality           string
	}{
		{"Frank Herbert - Dune (1965) [epub]", "Frank Herbert", "Dune", 1965, "epub"},
		{"Ursula K. Le Guin - The Left Hand of Darkness.mobi", "Ursula K. Le Guin", "The Left Hand of Darkness", 0, "mobi"},
		{"Author Name - Book Title (2019) (pdf, epub)", "Author Name", "Book Title", 2019, "epub"},
	}
	for _, c := range cases {
		p, ok := Book(c.in)
		if !ok || p.Author != c.author || p.Title != c.title || p.Year != c.year || p.Quality != c.quality {
			t.Errorf("%s: got %q %q %d %q (%v)", c.in, p.Author, p.Title, p.Year, p.Quality, ok)
		}
	}
}

func TestGuess(t *testing.T) {
	if p, _ := Guess("Show.S01E01.720p.HDTV", 0); p.Kind != "tv" {
		t.Errorf("episode guessed as %s", p.Kind)
	}
	if p, _ := Guess("Movie.2020.1080p.BluRay", 0); p.Kind != "movie" {
		t.Errorf("movie guessed as %s", p.Kind)
	}
	if p, _ := Guess("Artist - Album (2001) FLAC", 3000); p.Kind != "music" {
		t.Errorf("album guessed as %s", p.Kind)
	}
	if p, _ := Guess("Author - Book (2001) epub", 7020); p.Kind != "book" {
		t.Errorf("book guessed as %s", p.Kind)
	}
}

func TestAudioSubtitlesAndLanguage(t *testing.T) {
	for _, c := range []struct{ in, audio, subs, lang string }{
		{"Show.S01E02.1080p.WEB-DL.DDP5.1.H.264-FLUX", "DD+ 5.1", "", "en"},
		{"Show.S01E02.1080p.WEB-DL.DDP5.1.Atmos.H.264-FLUX", "DD+ 5.1 Atmos", "", "en"},
		{"Movie.2019.1080p.BluRay.DTS-HD.MA.7.1.x264-GRP", "DTS-HD MA 7.1", "", "en"},
		{"Movie.2019.2160p.UHD.BluRay.TrueHD.Atmos.7.1.HEVC-GRP", "TrueHD 7.1 Atmos", "", "en"},
		{"Pelicula 2020 [BluRay 1080p][AC3 5.1 Castellano][Sub Esp]", "AC3 5.1", "es", "es"},
		{"Serie 1x05 VOSE", "", "es", "en"},
		{"Movie.2020.1080p.WEBRip.AAC2.0.x264.MSubs-GRP", "AAC 2.0", "multi", "en"},
		{"Film.2021.VOSTFR.1080p.WEB", "", "fr", "en"},
		{"Show.S01E01.720p.HDTV.x264.ESub", "", "en", "en"},
	} {
		cl := Clean(c.in)
		p := core.Parsed{}
		Common(c.in, &p)
		if a := Audio(cl); a != c.audio {
			t.Errorf("%s: audio %q, want %q", c.in, a, c.audio)
		}
		if p.Subs != c.subs || p.Lang != c.lang {
			t.Errorf("%s: subs %q lang %q, want %q %q", c.in, p.Subs, p.Lang, c.subs, c.lang)
		}
	}
}
