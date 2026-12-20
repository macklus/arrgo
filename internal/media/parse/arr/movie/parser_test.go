// Ported from Radarr (GPL-3.0): src/NzbDrone.Core.Test/ParserTests/ParserFixture.cs,
// CrapParserFixture.cs, HashedReleaseFixture.cs, EditionParserFixture.cs,
// NormalizeTitleFixture.cs, SlugParserFixture.cs, UrlFixture.cs and
// RomanNumeralTests/RomanNumeralConversionFixture.cs, commit 9deb1d9d5e6db63a3e072b16a21a49554516e47e.
// The [TestCase] data is in cases_test.go.
//
// Skipped (they need code outside this package):
//   - ParserFixture.should_not_parse_wrong_language_in_title: asserts Languages
//     (LanguageParser).
//   - UrlFixture.should_not_parse_url_in_group: calls ReleaseGroupParser directly.
//   - HashedReleaseFixture: the Quality (QualityParser) and ReleaseGroup
//     (ReleaseGroupParser) assertions; the title assertion is kept.
//   - AnimeVersionFixture, QualityParserFixture, LanguageParserFixture,
//     ReleaseGroupParserFixture, IsoLanguagesFixture, SceneCheckerFixture,
//     ExtendedQualityParserRegex: quality, language and release-group packages.

package movie

import (
	"crypto/md5"
	"encoding/hex"
	"fmt"
	"math/rand"
	"os"
	"strings"
	"testing"

	"github.com/macklus/arrgo/internal/media/parse/arr"
)

// qualityStub stands in for QualityParser.ParseQualityName(x).Quality != Unknown on
// the bracket tags the fixtures contain ("[DVD]", "[Bluray-1080p]", "[Bluray720p]"...).
var qualityStub = arr.Re(`\b(bluray|blu-ray|dvd|web-?dl|webrip|hdtv|remux|sdtv|brrip|bdrip|\d{3,4}p)`, true)

func TestMain(m *testing.M) {
	QualityKnown = func(name string) bool { return arr.IsMatch(qualityStub, name) }
	os.Exit(m.Run())
}

func str(v any) string {
	if v == nil {
		return ""
	}
	return v.(string)
}

func parse(t *testing.T, title string, isDir bool) *MovieInfo {
	t.Helper()
	r, ok := Default().ParseMovieTitle(title, isDir)
	if !ok {
		t.Fatalf("%q: not parsed", title)
	}
	return r
}

func TestDefaultPatternsCompile(t *testing.T) {
	if _, errs := New(TitlePatterns()); len(errs) > 0 {
		t.Fatal(errs)
	}
	seen := map[string]bool{}
	for _, p := range append(TitlePatterns(), FolderPatterns()...) {
		if seen[p.Name] {
			t.Errorf("duplicate pattern name %q", p.Name)
		}
		seen[p.Name] = true
	}
}

func TestNewReportsBadPatterns(t *testing.T) {
	ps := append(TitlePatterns(), arr.Pattern{Name: "bad", Expr: `(`})
	p, errs := New(ps)
	if len(errs) != 1 || len(p.titles) != len(TitlePatterns()) {
		t.Fatalf("errs=%v titles=%d", errs, len(p.titles))
	}
}

func TestPatternRecorded(t *testing.T) {
	r := parse(t, "Movie.Title.2018.1080p.BluRay.x264-GRP", false)
	if r.Pattern != "08 Normal movie format, e.g. Mission.Impossible.3.2011" {
		t.Errorf("pattern %q", r.Pattern)
	}
	r = parse(t, "(1995) Movie Name", true)
	if r.Pattern != "12 Folder: year comes first" {
		t.Errorf("pattern %q", r.Pattern)
	}
}

func TestShouldRemoveAccentsFromTitle(t *testing.T) {
	if got := CleanMovieTitle("Carniv\u00E0le"); got != "carnivale" {
		t.Errorf("got %q", got)
	}
}

func TestShouldParseMovieTitle(t *testing.T) {
	for _, c := range ParserShouldParseMovieTitle {
		if got := parse(t, str(c[0]), false).PrimaryMovieTitle(); got != str(c[1]) {
			t.Errorf("%q: got %q, want %q", c[0], got, c[1])
		}
	}
}

func TestShouldParseAnimeMovieTitle(t *testing.T) {
	for _, c := range ParserShouldParseAnimeMovieTitle {
		r := parse(t, str(c[0]), false)
		if r.PrimaryMovieTitle() != str(c[1]) || r.ReleaseGroup != str(c[2]) || r.Year != c[3].(int) {
			t.Errorf("%q: got %q %q %d, want %v", c[0], r.PrimaryMovieTitle(), r.ReleaseGroup, r.Year, c[1:])
		}
	}
}

func TestShouldParseAnimeMovieTitleWithoutYear(t *testing.T) {
	for _, c := range ParserShouldParseAnimeMovieTitleWithoutYear {
		r := parse(t, str(c[0]), false)
		if r.PrimaryMovieTitle() != str(c[1]) || r.ReleaseGroup != str(c[2]) {
			t.Errorf("%q: got %q %q, want %v", c[0], r.PrimaryMovieTitle(), r.ReleaseGroup, c[1:])
		}
	}
}

func TestShouldParseGermanMovie(t *testing.T) {
	for _, c := range ParserShouldParseGermanMovie {
		r := parse(t, str(c[0]), false)
		if r.PrimaryMovieTitle() != str(c[1]) || r.Edition != str(c[2]) || r.Year != c[3].(int) {
			t.Errorf("%q: got %q %q %d, want %v", c[0], r.PrimaryMovieTitle(), r.Edition, r.Year, c[1:])
		}
	}
}

func TestShouldParseMovieAlternativeTitles(t *testing.T) {
	for _, c := range ParserShouldParseMovieAlternativeTitles {
		r := parse(t, str(c[0]), true)
		want := c[1].([]string)
		if fmt.Sprintf("%q", r.MovieTitles) != fmt.Sprintf("%q", want) {
			t.Errorf("%q: got %q, want %q", c[0], r.MovieTitles, want)
		}
	}
}

func TestShouldParseMovieFolderName(t *testing.T) {
	for _, c := range ParserShouldParseMovieFolderName {
		if got := parse(t, str(c[0]), true).PrimaryMovieTitle(); got != str(c[1]) {
			t.Errorf("%q: got %q, want %q", c[0], got, c[1])
		}
	}
}

func TestShouldParseMovieYear(t *testing.T) {
	for _, c := range ParserShouldParseMovieYear {
		if got := parse(t, str(c[0]), false).Year; got != c[1].(int) {
			t.Errorf("%q: got %d, want %d", c[0], got, c[1])
		}
	}
}

func TestShouldParseTmdbID(t *testing.T) {
	for _, c := range ParserShouldParseTmdbId {
		if got := parse(t, str(c[0]), false).TmdbID; got != c[1].(int) {
			t.Errorf("%q: got %d, want %d", c[0], got, c[1])
		}
	}
}

func TestShouldParseHardcodedSubs(t *testing.T) {
	for _, c := range ParserShouldParseHardcodedSubs {
		if got := parse(t, str(c[0]), false).HardcodedSubs; got != str(c[1]) {
			t.Errorf("%q: got %q, want %q", c[0], got, c[1])
		}
	}
}

func TestShouldParseImdbInTitle(t *testing.T) {
	for _, c := range ParserShouldParseImdbInTitle {
		if got := parse(t, str(c[0]), true).ImdbID; got != str(c[1]) {
			t.Errorf("%q: got %q, want %q", c[0], got, c[1])
		}
	}
}

func TestShouldNormalizeImdbID(t *testing.T) {
	for _, c := range ParserShouldNormalizeImdbid {
		if got := NormalizeImdbID(str(c[0])); got != str(c[1]) {
			t.Errorf("%q: got %q, want %q", c[0], got, c[1])
		}
	}
}

func notParsed(t *testing.T, title string) {
	t.Helper()
	if r, ok := Default().ParseMovieTitle(title, false); ok || r != nil {
		t.Errorf("%q: parsed as %+v", title, r)
	}
}

func TestShouldNotParseCrap(t *testing.T) {
	for _, c := range CrapParserShouldNotParseCrap {
		notParsed(t, str(c[0]))
	}
}

func TestShouldNotParseMD5(t *testing.T) {
	hash := "CRAPPY TEST SEED"
	for range 100 {
		sum := md5.Sum([]byte(hash))
		hash = strings.ToUpper(hex.EncodeToString(sum[:]))
		notParsed(t, hash)
	}
}

func TestShouldNotParseRandom(t *testing.T) {
	const charset = "0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"
	for _, c := range CrapParserShouldNotParseRandom {
		length := c[0].(int)
		for range 500 {
			b := make([]byte, length)
			for i := range b {
				b[i] = charset[rand.Intn(len(charset))]
			}
			notParsed(t, string(b))
		}
	}
}

func TestShouldNotParseFileNameWithoutProperSpacing(t *testing.T) {
	for _, c := range CrapParserShouldNotParseFileNameWithoutProperSpacing {
		notParsed(t, str(c[0]))
	}
}

func TestShouldNotParseInvalidReleaseName(t *testing.T) {
	for _, c := range CrapParserShouldNotParseInvalidReleaseName {
		notParsed(t, str(c[0]))
	}
}

// HashedReleaseFixture: paths are AsOsAgnostic() ("C:\Test\..." becomes "/Test/...").
// Only the title is asserted; quality and release group belong to other packages.
func TestShouldProperlyParseHashedReleases(t *testing.T) {
	cases := []struct{ path, title string }{
		{"/Test/Some.Hashed.Release.2018.720p.WEB-DL.AAC2.0.H.264-Mercury/0e895c37245186812cb08aab1529cf8ee389dd05.mkv", "Some Hashed Release"},
		{"/Test/0e895c37245186812cb08aab1529cf8ee389dd05/Some.Hashed.Release.2018.720p.WEB-DL.AAC2.0.H.264-Mercury.mkv", "Some Hashed Release"},
		{"/Test/Movie.2018.DVDRip.XviD-RADARR/AHFMZXGHEWD660.mkv", "Movie"},
		{"/Test/Movie.2018.1080p.BluRay.x264-RADARR/Backup_72023S02-12.mkv", "Movie"},
		{"/Test/Movie.2018.1080p.BluRay.x264/Backup_72023S02-12.mkv", "Movie"},
		{"/Test/Movie 2018 720p WEB-DL DD5 1 H 264-ECI/123.mkv", "Movie"},
		{"/Test/Movie 2018 720p WEB-DL DD5 1 H 264-ECI/abc.mkv", "Movie"},
		{"/Test/Movie 2018 720p WEB-DL DD5 1 H 264-ECI/b00bs.mkv", "Movie"},
		{"/Test/Movie.Title.2018.720p.HDTV.x264-NZBgeek/cgajsofuejsa501.mkv", "Movie Title"},
		{"/Test/Movie.2018.1080p.WEB-DL.DD5.1.H264-RARBG/170424_26.mkv", "Movie"},
		{"/Test/Movie.Title.2018.720p.HDTV.H.264/abc.xyz.af6021c37f7852.mkv", "Movie Title"},
	}
	for _, c := range cases {
		r, ok := Default().ParseMoviePath(c.path)
		if !ok || r.PrimaryMovieTitle() != c.title {
			t.Errorf("%q: got %+v, want %q", c.path, r, c.title)
		}
	}
}

func TestShouldParseEdition(t *testing.T) {
	for _, c := range EditionParserShouldParseEdition {
		if got := parse(t, str(c[0]), false).Edition; got != str(c[1]) {
			t.Errorf("%q: got %q, want %q", c[0], got, c[1])
		}
	}
}

func TestShouldNotParseEdition(t *testing.T) {
	for _, c := range EditionParserShouldNotParseEdition {
		if got := parse(t, str(c[0]), false).Edition; got != "" {
			t.Errorf("%q: got %q", c[0], got)
		}
	}
}

func cleanCases(t *testing.T, cases [][]any) {
	t.Helper()
	for _, c := range cases {
		if got := CleanMovieTitle(str(c[0])); got != str(c[1]) {
			t.Errorf("%q: got %q, want %q", c[0], got, c[1])
		}
	}
}

// format is C# string.Format with a single {0}.
func format(f, word string) string { return strings.ReplaceAll(f, "{0}", word) }

func formats(t *testing.T, words [][]any, fs []string, want func(word string) string) {
	t.Helper()
	for _, w := range words {
		word := str(w[0])
		for _, f := range fs {
			dirty := format(f, word)
			if got := CleanMovieTitle(dirty); got != want(word) {
				t.Errorf("%q: got %q, want %q", dirty, got, want(word))
			}
		}
	}
}

func TestNormalizeSeriesTitle(t *testing.T) {
	cleanCases(t, NormalizeTitleShouldNormalizeSeriesTitle)
}

func TestRemoveSpecialCharactersAndCasing(t *testing.T) {
	cleanCases(t, NormalizeTitleShouldRemoveSpecialCharactersAndCasing)
}

func TestRemoveCommonWordsFromMiddleOfTitle(t *testing.T) {
	formats(t, NormalizeTitleShouldRemoveCommonWordsFromMiddleOfTitle,
		[]string{"word.{0}.word", "word {0} word", "word-{0}-word"},
		func(string) string { return "wordword" })
}

func TestNotRemoveCommonWordsFromEndOfTitle(t *testing.T) {
	formats(t, NormalizeTitleShouldNotRemoveCommonWordsFromEndOfTitle,
		[]string{"word.word.{0}", "word-word-{0}", "word-word {0}"},
		func(w string) string { return "wordword" + strings.ToLower(w) })
}

func TestRemoveAFromMiddleOfTitle(t *testing.T) {
	formats(t, [][]any{{"a"}},
		[]string{"word.{0}.word", "word {0} word", "word-{0}-word"},
		func(string) string { return "wordword" })
}

func TestNotRemoveAWhenAtStartOfAcronym(t *testing.T) {
	formats(t, [][]any{{"a"}},
		[]string{"word.{0}.N.K.L.E.word", "word {0} N K L E word", "word-{0}-N-K-L-E-word"},
		func(string) string { return "wordankleword" })
}

func TestNotRemoveAWhenAtEndOfAcronym(t *testing.T) {
	formats(t, [][]any{{"a"}},
		[]string{"word.N.K.L.E.{0}.word", "word N K L E {0} word", "word-N-K-L-E-{0}-word"},
		func(string) string { return "wordnkleaword" })
}

func TestNotRemoveCommonWordsInTheMiddleOfWord(t *testing.T) {
	formats(t, NormalizeTitleShouldNotRemoveCommonWordsInTheMiddleOfWord,
		[]string{"word.{0}word", "word {0}word", "word-{0}word", "word{0}.word", "word{0}-word", "word{0}-word"},
		func(w string) string { return "word" + strings.ToLower(w) + "word" })
}

func TestNotRemoveFromTheBeginningOfTheTitle(t *testing.T) {
	cleanCases(t, NormalizeTitleShouldNotRemoveFromTheBeginningOfTheTitle)
}

func TestNotCleanWordFromBeginningOfString(t *testing.T) {
	formats(t, NormalizeTitleShouldNotCleanWordFromBeginningOfString,
		[]string{"{0}.word.word", "{0}-word-word", "{0} word word"},
		func(w string) string { return w + "wordword" })
}

func TestNotCleanTrailingA(t *testing.T) {
	if got := CleanMovieTitle("Tokyo Ghoul A"); got != "tokyoghoula" {
		t.Errorf("got %q", got)
	}
}

func slugCases(t *testing.T, cases [][]any, fn func(in string) string, want func(c []any) string) {
	t.Helper()
	for _, c := range cases {
		if got := fn(str(c[0])); got != want(c) {
			t.Errorf("%q: got %q, want %q", c[0], got, want(c))
		}
	}
}

func fixed(s string) func([]any) string { return func([]any) string { return s } }
func col(i int) func([]any) string      { return func(c []any) string { return str(c[i]) } }

func TestSlug(t *testing.T) {
	slugCases(t, SlugParserShouldReplaceAccents, URLSlug, col(1))
	slugCases(t, SlugParserShouldReplaceSpecialCharacters, URLSlug, fixed("testresult"))
	slugCases(t, SlugParserShouldLowercaseCapitals, URLSlug, fixed("this-is-a-mixed-case-sensitive-value"))
	slugCases(t, SlugParserShouldTrimTrailingDashesAndUnderscores, URLSlug, fixed("test"))
	slugCases(t, SlugParserShouldReplaceSpacesWithDash, URLSlug, fixed("test-result"))
	slugCases(t, SlugParserShouldReplaceDoubleOccurence, URLSlug, col(1))
	slugCases(t, SlugParserShouldReplaceSpecialCharactersWithDashWhenEnabled,
		func(s string) string { return ToURLSlug(s, true, "-_", "-_") }, fixed("test-result"))
	slugCases(t, SlugParserShouldNotReplaceSpecialCharactersWithDashWhenDisabled,
		func(s string) string { return ToURLSlug(s, false, "-_", "-_") }, fixed("testresult"))
	for _, c := range SlugParserShouldTrimTrailingDashesAndUnderscoresBasedOnList {
		if got := ToURLSlug(str(c[0]), false, str(c[1]), ""); got != str(c[2]) {
			t.Errorf("trim %v: got %q", c, got)
		}
	}
	for _, c := range SlugParserShouldReplaceDuplicateCharactersBasedOnList {
		if got := ToURLSlug(str(c[0]), false, "", str(c[1])); got != str(c[2]) {
			t.Errorf("dedupe %v: got %q", c, got)
		}
	}
	// should_handle_{null,empty}_{trim,dedupe}_parameters (null and "" are both "").
	for _, a := range [][2]string{{"", "-_"}, {"-_", ""}} {
		if got := ToURLSlug("test", false, a[0], a[1]); got != "test" {
			t.Errorf("%v: got %q", a, got)
		}
	}
}

func TestShouldNotParseURLInName(t *testing.T) {
	for _, c := range UrlShouldNotParseUrlInName {
		got := CleanMovieTitle(parse(t, str(c[0]), false).PrimaryMovieTitle())
		if want := CleanMovieTitle(str(c[1])); got != want {
			t.Errorf("%q: got %q, want %q", c[0], got, want)
		}
	}
}

// RomanNumeralConversionFixture over [Range(1, 20)]; the expected values are those of
// Files/ArabicRomanNumeralDictionary.JSON.
var romanExpected = []string{"", "I", "II", "III", "IV", "V", "VI", "VII", "VIII", "IX", "X",
	"XI", "XII", "XIII", "XIV", "XV", "XVI", "XVII", "XVIII", "XIX", "XX"}

func TestRomanNumeralConversion(t *testing.T) {
	for n := 1; n <= 20; n++ {
		if got := RomanNumeral(n).String(); got != romanExpected[n] {
			t.Errorf("%d: got %q", n, got)
		}
		if got := ParseRomanNumeral(romanExpected[n]).ToInt(); got != n {
			t.Errorf("%q: got %d", romanExpected[n], got)
		}
	}
	if m := ArabicRomanNumeralDictionary(0); len(m) != 20 || m[14] != "XIV" {
		t.Errorf("mapping %v", m)
	}
}
