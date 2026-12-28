package parse

import (
	"encoding/json"
	"os"
	"regexp"
	"slices"
	"testing"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/kit/textnorm"
	arrmovie "github.com/macklus/arrgo/internal/media/parse/arr/movie"
	arrtv "github.com/macklus/arrgo/internal/media/parse/arr/tv"
)

// reExplicitSeason marks the names where arrgo deliberately differs from Sonarr: an
// explicit season before an episode number ("Show S2 - 07"), read as S02E07 instead of
// Sonarr's absolute 7 (Sonarr corrects it later with scene mappings arrgo lacks).
var reExplicitSeason = regexp.MustCompile(`(?i)\bS\d{1,2}\s*-\s*(?:EP?|Episode\s*)?\d`)

// Every Sonarr test name the Sonarr port reads right, the full parser (Sonarr port plus
// arrgo's rules) reads right too, except the deliberate differences above.
func TestSonarrCorpusThroughFullParser(t *testing.T) {
	b, err := os.ReadFile("arr/tv/testdata/sonarr_cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var d map[string]map[string][][]any
	if err := json.Unmarshal(b, &d); err != nil {
		t.Fatal(err)
	}
	num := func(v any) int { f, _ := v.(float64); return int(f) }
	same := func(a, b string) bool {
		return arrtv.CleanSeriesTitle(a) == arrtv.CleanSeriesTitle(b) || textnorm.Title(a) == textnorm.Title(b)
	}
	type tc struct {
		in    string
		check func(core.Parsed) bool
	}
	var cases []tc
	// Names without a series title ("S03E01.S03E02.720p", "2x04x05.720p") are files that
	// take the title from their folder: arrgo reads them with TVPath, not as release names.
	untitled := func(r []any) bool { s, _ := r[1].(string); return s == "" }
	for _, r := range d["SingleEpisodeParserFixture"]["should_parse_single_episode"] {
		if untitled(r) {
			continue
		}
		cases = append(cases, tc{r[0].(string), func(p core.Parsed) bool {
			return same(p.Title, r[1].(string)) && p.Season == num(r[2]) && p.Episode == num(r[3])
		}})
	}
	for _, r := range d["MultiEpisodeParserFixture"]["should_parse_multiple_episodes"] {
		if untitled(r) {
			continue
		}
		var eps []int
		for _, e := range r[3].([]any) {
			eps = append(eps, num(e))
		}
		cases = append(cases, tc{r[0].(string), func(p core.Parsed) bool {
			return same(p.Title, r[1].(string)) && p.Season == num(r[2]) && slices.Equal(p.Episodes, eps)
		}})
	}
	for _, r := range d["AbsoluteEpisodeNumberParserFixture"]["should_parse_absolute_numbers"] {
		if untitled(r) {
			continue
		}
		cases = append(cases, tc{r[0].(string), func(p core.Parsed) bool { return same(p.Title, r[1].(string)) && p.Absolute == num(r[2]) }})
	}
	for _, r := range d["DailyEpisodeParserFixture"]["should_parse_daily_episode"] {
		if untitled(r) {
			continue
		}
		cases = append(cases, tc{r[0].(string), func(p core.Parsed) bool { return same(p.Title, r[1].(string)) && p.AirDate != "" }})
	}
	for _, r := range d["SeasonParserFixture"]["should_parse_full_season_release"] {
		if untitled(r) {
			continue
		}
		cases = append(cases, tc{r[0].(string), func(p core.Parsed) bool {
			return same(p.Title, r[1].(string)) && p.Season == num(r[2]) && p.FullSeason
		}})
	}
	if len(cases) < 400 {
		t.Fatalf("only %d corpus cases", len(cases))
	}
	rs := Rules()
	checked := 0
	for _, c := range cases {
		if sp, _, ok := rs.sonarrTV(c.in); !ok || !c.check(sp) {
			continue // the mapping of this case differs from Sonarr's own assertion (year in the title...)
		}
		checked++
		p, _, ok := rs.parseTV(c.in, false)
		// arrgo moves an alternative title in brackets out of the title ("Series E
		// (Series J)"): put back, it is Sonarr's title.
		whole := p
		if len(p.AltTitles) > 0 {
			whole.Title = p.Title + " (" + p.AltTitles[0] + ")"
		}
		if ok && (c.check(p) || c.check(whole)) || ok && episodic(p) && reExplicitSeason.MatchString(c.in) {
			continue
		}
		t.Errorf("%q: full parser got %+v (%v)", c.in, p, ok)
	}
	if checked < 350 {
		t.Fatalf("only %d cases checked", checked)
	}
}

// Radarr's title cases read by the full movie parser.
func TestRadarrTitlesThroughFullParser(t *testing.T) {
	for _, r := range radarrMovieTitles {
		in, want := r[0].(string), r[1].(string)
		if p, ok := Movie(in); !ok || arrmovie.CleanMovieTitle(p.Title) != arrmovie.CleanMovieTitle(want) {
			t.Errorf("%q: got %q (%v), want %q", in, p.Title, ok, want)
		}
	}
}

// radarrMovieTitles are Radarr's ParserFixture.should_parse_movie_title cases (GPL-3.0,
// commit 9deb1d9d5e6db63a3e072b16a21a49554516e47e).
var radarrMovieTitles = [][]any{
	{"The.Movie.from.U.N.C.L.E.2015.1080p.BluRay.x264-SPARKS", "The Movie from U.N.C.L.E."},
	{"1776.1979.EXTENDED.720p.BluRay.X264-AMIABLE", "1776"},
	{"MY MOVIE (2016) [R][Action, Horror][720p.WEB-DL.AVC.8Bit.6ch.AC3].mkv", "MY MOVIE"},
	{"R.I.P.D.2013.720p.BluRay.x264-SPARKS", "R.I.P.D."},
	{"V.H.S.2.2013.LIMITED.720p.BluRay.x264-GECKOS", "V.H.S. 2"},
	{"This Is A Movie (1999) [IMDB #] <Genre, Genre, Genre> {ACTORS} !DIRECTOR +MORE_SILLY_STUFF_NO_ONE_NEEDS ?", "This Is A Movie"},
	{"We Are the Movie!.2013.720p.H264.mkv", "We Are the Movie!"},
	{"(500).Days.Of.Movie.(2009).DTS.1080p.BluRay.x264.NLsubs", "(500) Days Of Movie"},
	{"To.Live.and.Movie.in.L.A.1985.1080p.BluRay", "To Live and Movie in L.A."},
	{"A.I.Artificial.Movie.(2001)", "A.I. Artificial Movie"},
	{"A.Movie.Name.(1998)", "A Movie Name"},
	{"www.Torrenting.com - Movie.2008.720p.X264-DIMENSION", "Movie"},
	{"www.5MovieRulz.tc - Movie (2000) Malayalam HQ HDRip - x264 - AAC - 700MB.mkv", "Movie"},
	{"Movie: The Movie World 2013", "Movie: The Movie World"},
	{"Movie.The.Final.Chapter.2016", "Movie The Final Chapter"},
	{"Der.Movie.James.German.Bluray.FuckYou.Pso.Why.cant.you.follow.scene.rules.1998", "Der Movie James"},
	{"Movie.German.DL.AC3.Dubbed..BluRay.x264-PsO", "Movie"},
	{"Valana la Movie TRUEFRENCH BluRay 720p 2016 kjhlj", "Valana la Movie"},
	{"Mission Movie: Rogue Movie (2015)�[XviD - Ita Ac3 - SoftSub Ita]azione, spionaggio, thriller *Prima Visione* Team mulnic Tom Cruise", "Mission Movie: Rogue Movie"},
	{"Movie.Movie.2000.FRENCH..BluRay.-AiRLiNE", "Movie Movie"},
	{"My Movie 1999 German Bluray", "My Movie"},
	{"Leaving Movie by Movie (1897) [DVD].mp4", "Leaving Movie by Movie"},
	{"Movie.2018.1080p.AMZN.WEB-DL.DD5.1.H.264-NTG", "Movie"},
	{"Movie.Title.Imax.2018.1080p.AMZN.WEB-DL.DD5.1.H.264-NTG", "Movie Title"},
	{"World.Movie.Z.EXTENDED.2013.German.DL.1080p.BluRay.AVC-XANOR", "World Movie Z"},
	{"World.Movie.Z.2.EXTENDED.2013.German.DL.1080p.BluRay.AVC-XANOR", "World Movie Z 2"},
	{"G.I.Movie.Movie.2013.THEATRiCAL.COMPLETE.BLURAY-GLiMMER", "G.I. Movie Movie"},
	{"www.Torrenting.org - Movie.2008.720p.X264-DIMENSION", "Movie"},
	{"Fear Street 1994 (2021) 1080p WEBRip 5.1 x264 -YTS", "Fear Street 1994"},
	{"Blade Runner 2049 (2017) 1080p BluRay x264-RlsGrp", "Blade Runner 2049"},
	{"Wonder Woman 1984 (2020) WEBDL-2160p.mkv", "Wonder Woman 1984"},
	{"The.French.Movie.2013.720p.BluRay.x264 - ROUGH[PublicHD]", "The French Movie"},
	{"The.Good.German.2006.720p.BluRay.x264-RlsGrp", "The Good German"},
}
