// Tests ported from Sonarr and Radarr (GPL-3.0) to Go for arrgo.
//
//	Sonarr src/NzbDrone.Core.Test/ParserTests/LanguageParserFixture.cs, IsoLanguagesFixture.cs
//	       (commit a9236f8c8240f11fdc55a66b359a277e34677c4e)
//	Radarr src/NzbDrone.Core.Test/ParserTests/LanguageParserFixture.cs, IsoLanguagesFixture.cs
//	       (commit 9deb1d9d5e6db63a3e072b16a21a49554516e47e)
//
// The case data lives in fixtures_test.go (generated from the [TestCase] attributes).
//
// Some upstream tests call the full title parser (Sonarr Parser.ParseTitle, Radarr
// Parser.ParseMovieTitle) and assert on its Languages. That parser lives outside this
// package: Sonarr passes ParsedEpisodeInfo.ReleaseTokens (the text after the episode
// number) to ParseLanguages, Radarr the title with the movie title replaced by "A Movie"
// and the release group by "RlsGrp". Those cases run here against ParseLanguages on the
// whole title; the ones where that differs from the full parser are listed in
// viaTitleDivergent and skipped (the tv / movie packages cover them end to end).
//
// Copyright (c) Team Sonarr / Team Radarr; ported to Go for arrgo.

package language

import (
	"slices"
	"strings"
	"testing"
)

type fixtureCase struct {
	method string
	args   []any
}

// spec is what one upstream test method asserts on ParseLanguages.
type spec struct {
	viaTitle bool       // upstream goes through Parser.ParseTitle / ParseMovieTitle
	contains []Language // result.Should().Contain(each)
	exact    []Language // result.Should().BeEquivalentTo(...) (any order)
	count    int        // result.Count.Should().Be(count) when > 0
	first    *Language  // result.First().Id.Should().Be(...)
}

func has(l ...Language) []Language { return l }

var sonarrSpecs = map[string]spec{
	"should_parse_language_unknown":                                                 {contains: has(Unknown)},
	"should_parse_language_english":                                                 {contains: has(English)},
	"should_parse_language_french":                                                  {contains: has(French)},
	"should_parse_language_spanish":                                                 {contains: has(Spanish)},
	"should_parse_language_french_english":                                          {contains: has(French, English)},
	"should_parse_language_german":                                                  {contains: has(German)},
	"should_parse_language_italian":                                                 {contains: has(Italian)},
	"should_parse_language_danish":                                                  {contains: has(Danish)},
	"should_parse_language_dutch":                                                   {contains: has(Dutch)},
	"should_parse_language_japanese":                                                {contains: has(Japanese)},
	"should_parse_language_icelandic":                                               {contains: has(Icelandic)},
	"should_parse_language_chinese":                                                 {contains: has(Chinese)},
	"should_parse_language_korean":                                                  {contains: has(Korean)},
	"should_parse_language_latvian":                                                 {contains: has(Latvian)},
	"should_parse_language_russian":                                                 {contains: has(Russian)},
	"should_parse_language_polish":                                                  {contains: has(Polish)},
	"should_parse_language_vietnamese":                                              {contains: has(Vietnamese)},
	"should_parse_language_swedish":                                                 {contains: has(Swedish)},
	"should_parse_language_norwegian":                                               {contains: has(Norwegian)},
	"should_parse_language_finnish":                                                 {contains: has(Finnish)},
	"should_parse_language_turkish":                                                 {contains: has(Turkish)},
	"should_parse_language_portuguese":                                              {contains: has(Portuguese)},
	"should_parse_language_flemish":                                                 {contains: has(Flemish)},
	"should_parse_language_greek":                                                   {contains: has(Greek)},
	"should_parse_language_hungarian":                                               {contains: has(Hungarian)},
	"should_parse_language_hebrew":                                                  {contains: has(Hebrew)},
	"should_parse_language_lithuanian":                                              {contains: has(Lithuanian)},
	"should_parse_language_czech":                                                   {contains: has(Czech)},
	"should_parse_language_arabic":                                                  {contains: has(Arabic)},
	"should_parse_language_hindi":                                                   {contains: has(Hindi)},
	"should_parse_language_bulgarian":                                               {contains: has(Bulgarian)},
	"should_parse_language_malayalam":                                               {contains: has(Malayalam)},
	"should_parse_language_ukrainian":                                               {contains: has(Ukrainian)},
	"should_parse_language_slovak":                                                  {contains: has(Slovak)},
	"should_parse_language_thai":                                                    {contains: has(Thai)},
	"should_parse_language_portuguese_brazil":                                       {contains: has(PortugueseBrazil)},
	"should_parse_language_spanish_latino":                                          {contains: has(SpanishLatino)},
	"should_parse_language_romanian":                                                {contains: has(Romanian)},
	"should_parse_language_catalan":                                                 {contains: has(Catalan)},
	"should_parse_hindi_and_english":                                                {exact: has(Hindi, English)},
	"should_parse_spanish_and_catalan":                                              {exact: has(Spanish, Catalan)},
	"should_parse_english_spanish_and_catalan":                                      {exact: has(English, Spanish, Catalan)},
	"should_add_original_language_to_german_release_with_dl_tag":                    {viaTitle: true, count: 2, contains: has(German, Original)},
	"should_not_add_original_language_to_german_release_when_title_contains_web_dl": {viaTitle: true, count: 1, contains: has(German)},
	"should_add_original_language_and_english_to_german_release_with_ml_tag":        {viaTitle: true, count: 3, contains: has(German, Original, English)},
	"should_parse_original_title_from_release_name":                                 {viaTitle: true, count: 1, contains: has(Original)},
	"should_parse_english_and_ukranian":                                             {viaTitle: true, count: 2, contains: has(Ukrainian, English)},
	"should_parse_turkish_and_ukranian":                                             {viaTitle: true, count: 2, contains: has(Ukrainian, Turkish)},
	"should_parse_azerbaijani":                                                      {viaTitle: true, count: 1, contains: has(Azerbaijani)},
	"should_parse_uzbek":                                                            {viaTitle: true, count: 1, contains: has(Uzbek)},
	"should_parse_language_urdu":                                                    {contains: has(Urdu)},
	"should_parse_language_romansh":                                                 {contains: has(Romansh)},
	"should_parse_language_georgian":                                                {contains: has(Georgian)},
	"should_parse_language_russian_and_georgian":                                    {exact: has(Russian, Georgian)},
	"should_parse_language_irish":                                                   {contains: has(Irish)},
	"should_parse_language_english_french_german_italian_portuguese_spanish":        {exact: has(English, French, German, Italian, Portuguese, Spanish)},
}

var spanishLatino = SpanishLatino

var radarrSpecs = map[string]spec{
	"should_parse_language_english":                                                 {viaTitle: true, contains: has(English)},
	"should_parse_language_unknown":                                                 {viaTitle: true, contains: has(Unknown)},
	"should_parse_language_french":                                                  {viaTitle: true, contains: has(French)},
	"should_parse_language_french_english":                                          {viaTitle: true, contains: has(French, English)},
	"should_parse_language_spanish":                                                 {viaTitle: true, contains: has(Spanish)},
	"should_parse_language_german":                                                  {viaTitle: true, contains: has(German)},
	"should_parse_language_italian":                                                 {viaTitle: true, contains: has(Italian)},
	"should_parse_language_danish":                                                  {viaTitle: true, contains: has(Danish)},
	"should_parse_language_dutch":                                                   {viaTitle: true, contains: has(Dutch)},
	"should_parse_language_japanese":                                                {viaTitle: true, contains: has(Japanese)},
	"should_parse_language_icelandic":                                               {viaTitle: true, contains: has(Icelandic)},
	"should_parse_language_chinese":                                                 {viaTitle: true, contains: has(Chinese)},
	"should_parse_language_russian":                                                 {viaTitle: true, contains: has(Russian)},
	"should_parse_language_romanian":                                                {viaTitle: true, contains: has(Romanian)},
	"should_parse_language_hindi":                                                   {viaTitle: true, contains: has(Hindi)},
	"should_parse_language_thai":                                                    {viaTitle: true, contains: has(Thai)},
	"should_parse_language_bulgarian":                                               {viaTitle: true, contains: has(Bulgarian)},
	"should_parse_language_brazilian_portuguese":                                    {viaTitle: true, contains: has(PortugueseBrazil)},
	"should_parse_language_polish":                                                  {viaTitle: true, contains: has(Polish)},
	"should_parse_language_polish_subbed":                                           {viaTitle: true, contains: has(Unknown)},
	"should_parse_language_vietnamese":                                              {viaTitle: true, contains: has(Vietnamese)},
	"should_parse_language_swedish":                                                 {viaTitle: true, contains: has(Swedish)},
	"should_parse_language_norwegian":                                               {viaTitle: true, contains: has(Norwegian)},
	"should_parse_language_finnish":                                                 {viaTitle: true, contains: has(Finnish)},
	"should_parse_language_turkish":                                                 {viaTitle: true, contains: has(Turkish)},
	"should_parse_language_portuguese":                                              {viaTitle: true, contains: has(Portuguese)},
	"should_parse_language_flemish":                                                 {viaTitle: true, contains: has(Flemish)},
	"should_parse_language_greek":                                                   {viaTitle: true, contains: has(Greek)},
	"should_parse_language_korean":                                                  {viaTitle: true, contains: has(Korean)},
	"should_parse_language_hungarian":                                               {viaTitle: true, contains: has(Hungarian)},
	"should_parse_language_hebrew":                                                  {viaTitle: true, contains: has(Hebrew)},
	"should_parse_language_lithuanian":                                              {viaTitle: true, contains: has(Lithuanian)},
	"should_parse_language_czech":                                                   {viaTitle: true, contains: has(Czech)},
	"should_parse_language_arabic":                                                  {viaTitle: true, contains: has(Arabic)},
	"should_parse_language_ukrainian":                                               {viaTitle: true, contains: has(Ukrainian)},
	"should_parse_language_ukrainian_multi":                                         {viaTitle: true, contains: has(Ukrainian)},
	"should_parse_language_persian":                                                 {viaTitle: true, contains: has(Persian)},
	"should_parse_language_bengali":                                                 {viaTitle: true, contains: has(Bengali)},
	"should_parse_language_telugu":                                                  {viaTitle: true, contains: has(Telugu)},
	"should_parse_language_slovak":                                                  {viaTitle: true, contains: has(Slovak)},
	"should_parse_language_latvian":                                                 {viaTitle: true, contains: has(Latvian)},
	"should_parse_language_spanish_latino":                                          {first: &spanishLatino},
	"should_parse_language_catalan":                                                 {viaTitle: true, contains: has(Catalan)},
	"should_parse_language_malayalam":                                               {contains: has(Malayalam)},
	"should_parse_language_kannada":                                                 {contains: has(Kannada)},
	"should_parse_language_albanian":                                                {contains: has(Albanian)},
	"should_parse_language_afrikaans":                                               {contains: has(Afrikaans)},
	"should_parse_language_marathi":                                                 {contains: has(Marathi)},
	"should_parse_language_tagalog":                                                 {contains: has(Tagalog)},
	"should_parse_language_urdu":                                                    {contains: has(Urdu)},
	"should_parse_language_romansh":                                                 {contains: has(Romansh)},
	"should_parse_language_mongolian":                                               {contains: has(Mongolian)},
	"should_parse_language_georgian":                                                {contains: has(Georgian)},
	"should_parse_language_irish":                                                   {contains: has(Irish)},
	"should_add_original_language_to_german_release_with_dl_tag":                    {viaTitle: true, count: 2, contains: has(German, Original)},
	"should_not_add_original_language_to_german_release_when_title_contains_web_dl": {viaTitle: true, count: 1, contains: has(German)},
	"should_parse_original_title_from_release_name":                                 {viaTitle: true, count: 1, contains: has(Original)},
	"should_add_original_language_and_english_to_german_release_with_ml_tag":        {viaTitle: true, count: 3, contains: has(German, Original, English)},
}

// viaTitleDivergent lists the full-parser cases whose result depends on what the title
// parser strips before calling ParseLanguages (key: app + title).
var viaTitleDivergent = map[string]string{
	"Radarr The Danish Movie 2015":                       `ParseMovieTitle replaces the movie title ("The Danish Movie") with "A Movie" first`,
	"Radarr Movie.Title.2010.720p.BluRay.x264.-[YTS.LT]": `ParseMovieTitle replaces the release group ("YTS.LT") with "RlsGrp" first, so LT is not read as Lithuanian`,
}

func check(s spec, got []Language) string {
	if s.count > 0 && len(got) != s.count {
		return "count"
	}
	for _, l := range s.contains {
		if !slices.Contains(got, l) {
			return "missing " + l.Name
		}
	}
	if s.exact != nil {
		if len(got) != len(s.exact) {
			return "not equivalent"
		}
		for _, l := range s.exact {
			if !slices.Contains(got, l) {
				return "not equivalent"
			}
		}
	}
	if s.first != nil && (len(got) == 0 || got[0] != *s.first) {
		return "first"
	}
	return ""
}

func str(v any) string {
	s, _ := v.(string)
	return s
}

func runLanguageFixture(t *testing.T, app App, appName string, cases []fixtureCase, specs map[string]spec) {
	for i, c := range cases {
		title := str(c.args[0])
		switch c.method {
		case "should_parse_subtitle_language_unknown":
			if got := ParseSubtitleLanguage(app, title); got != Unknown {
				t.Errorf("%s #%d %s(%q) = %v, want Unknown", appName, i, c.method, title, got)
			}
		case "should_parse_subtitle_language_english", "should_parse_subtitle_language":
			if got := ParseSubtitleLanguage(app, title); got != English {
				t.Errorf("%s #%d %s(%q) = %v, want English", appName, i, c.method, title, got)
			}
		case "should_parse_language_regardless_of_culture":
			// Upstream switches CurrentCulture to tr-TR; Go's lower-casing is culture free.
			want, err := FromName(app, str(c.args[1]))
			if err != nil {
				t.Fatal(err)
			}
			if got := ParseLanguages(app, title); !slices.Contains(got, want) {
				t.Errorf("%s #%d %s(%q) = %v, want it to contain %v", appName, i, c.method, title, got, want)
			}
		case "should_parse_title_and_tags":
			info := ParseSubtitleLanguageInformation(app, title)
			wantTags, _ := c.args[1].([]string)
			wantLang, err := FromName(app, str(c.args[3]))
			if err != nil {
				t.Fatal(err)
			}
			gotTags := slices.Clone(info.LanguageTags)
			slices.Sort(gotTags)
			wantSorted := slices.Clone(wantTags)
			slices.Sort(wantSorted)
			titleOK := false
			if c.args[2] == nil {
				titleOK = info.Title == nil
			} else {
				// FluentAssertions' string BeEquivalentTo ignores case.
				titleOK = info.Title != nil && strings.EqualFold(*info.Title, str(c.args[2]))
			}
			if !slices.Equal(gotTags, wantSorted) || !titleOK || info.Language != wantLang {
				gotTitle := "<nil>"
				if info.Title != nil {
					gotTitle = *info.Title
				}
				t.Errorf("%s #%d %s(%q) = tags %v title %q lang %v, want %v %v %v",
					appName, i, c.method, title, info.LanguageTags, gotTitle, info.Language, wantTags, c.args[2], wantLang)
			}
		case "should_not_parse_false_title":
			info := ParseSubtitleLanguageInformation(app, title)
			if info.Language != Unknown || len(info.LanguageTags) != 0 || info.RawTitle != nil {
				t.Errorf("%s #%d %s(%q) = %+v", appName, i, c.method, title, info)
			}
		default:
			s, ok := specs[c.method]
			if !ok {
				t.Errorf("%s #%d: no spec for %s", appName, i, c.method)
				continue
			}
			got := ParseLanguages(app, title)
			fail := check(s, got)
			key := appName + " " + title
			if reason, divergent := viaTitleDivergent[key]; divergent {
				if fail == "" {
					t.Errorf("%s #%d %s(%q) now passes; drop it from viaTitleDivergent", appName, i, c.method, title)
				} else {
					t.Logf("skip %s #%d %s(%q): %s", appName, i, c.method, title, reason)
				}
				continue
			}
			if fail != "" {
				t.Errorf("%s #%d %s(%q) = %v (%s)", appName, i, c.method, title, got, fail)
			}
		}
	}
}

func TestSonarrLanguageParserFixture(t *testing.T) {
	runLanguageFixture(t, TV, "Sonarr", sonarrLanguageCases, sonarrSpecs)
}

func TestRadarrLanguageParserFixture(t *testing.T) {
	runLanguageFixture(t, Movie, "Radarr", radarrLanguageCases, radarrSpecs)
}

// Sonarr [Test] should_parse_subtitle_language_regardless_of_culture.
func TestSonarrSubtitleLanguageRegardlessOfCulture(t *testing.T) {
	if got := ParseSubtitleLanguage(TV, "Series Title - S01E01 - Pilot.IT.sub"); got != Italian {
		t.Errorf("got %v, want Italian", got)
	}
}

var isoSpecs = map[string]Language{
	"should_return_iso_language_for_English":           English,
	"should_return_portuguese":                         Portuguese,
	"should_lookup_cze_via_alternate_iso_code_mapping": Czech,
	"should_return_urdu":                               Urdu,
	"should_return_romansh":                            Romansh,
	"should_return_georgian":                           Georgian,
	"should_return_irish":                              Irish,
	"should_return_telugu":                             Telugu,
	"should_return_afrikaans":                          Afrikaans,
	"should_return_marathi":                            Marathi,
	"should_return_tagalog":                            Tagalog,
	"should_return_mongolian":                          Mongolian,
	"should_return_bengali":                            Bengali,
}

func runIsoFixture(t *testing.T, app App, appName string, cases []fixtureCase) {
	for i, c := range cases {
		code := str(c.args[0])
		got := Find(app, code)
		switch c.method {
		case "unknown_or_invalid_code_should_return_null", "should_not_return_portuguese":
			if got != nil {
				t.Errorf("%s #%d %s(%q) = %v, want nil", appName, i, c.method, code, got.Language)
			}
		case "should_find_iso_language_regardless_of_culture":
			want, err := FromName(app, str(c.args[1]))
			if err != nil {
				t.Fatal(err)
			}
			if got == nil || got.Language != want {
				t.Errorf("%s #%d %s(%q) = %v, want %v", appName, i, c.method, code, got, want)
			}
		default:
			want, ok := isoSpecs[c.method]
			if !ok {
				t.Errorf("%s #%d: no spec for %s", appName, i, c.method)
				continue
			}
			if got == nil || got.Language != want {
				t.Errorf("%s #%d %s(%q) = %v, want %v", appName, i, c.method, code, got, want)
			}
		}
	}
}

func TestSonarrIsoLanguagesFixture(t *testing.T) { runIsoFixture(t, TV, "Sonarr", sonarrIsoCases) }

func TestRadarrIsoLanguagesFixture(t *testing.T) { runIsoFixture(t, Movie, "Radarr", radarrIsoCases) }

func TestCodesAndPrimary(t *testing.T) {
	tests := []struct {
		langs   []Language
		codes   []string
		primary string
	}{
		{nil, []string{}, ""},
		{has(Unknown), []string{}, ""},
		{has(German, Original), []string{"de"}, "de"},
		{has(German, Original, English), []string{"de", "en"}, "multi"},
		{has(Multi), []string{"multi"}, "multi"},
		{has(Multi, French), []string{"multi", "fr"}, "multi"},
		{has(Portuguese, PortugueseBrazil), []string{"pt"}, "pt"},
		{has(Telugu), []string{"te"}, "te"},
		{has(Azerbaijani), []string{"az"}, "az"},
		{has(Any), []string{}, ""},
	}
	for _, tt := range tests {
		if got := Codes(tt.langs); !slices.Equal(got, tt.codes) {
			t.Errorf("Codes(%v) = %v, want %v", tt.langs, got, tt.codes)
		}
		if got := Primary(tt.langs); got != tt.primary {
			t.Errorf("Primary(%v) = %q, want %q", tt.langs, got, tt.primary)
		}
	}
	if FindByCode("bn") == nil || FindByCode("bn").Language != Bengali {
		t.Error("FindByCode(bn) should fall back to Radarr's table")
	}
	if l := FindByName(Movie, " Norwegian Bokmal "); l == nil || l.Language != Norwegian {
		t.Errorf("FindByName(Movie, Norwegian Bokmal) = %v", l)
	}
	if l := FindByName(TV, "portuguese (brazil)"); l == nil || l.Language != PortugueseBrazil {
		t.Errorf("FindByName(TV, portuguese (brazil)) = %v", l)
	}
}
