// Ported from Sonarr (GPL-3.0): src/NzbDrone.Core.Test/ParserTests/*.cs, commit
// a9236f8c8240f11fdc55a66b359a277e34677c4e. The [TestCase] data of the fixtures listed in
// testdata/sonarr_cases.json was converted with a script; each method below asserts what
// the upstream test method asserts.
//
// Skipped upstream cases (they need code outside this package):
//   - ParserFixture.should_parse_quality_from_extension (2): QualityParser.
//   - ParserFixture.should_parse_language_after_parsing_title (1): LanguageParser.
//   - SeasonTitleParserFixture.should_populate_the_fields_the_decision_engine_reads (2):
//     quality and languages.
//   - UrlFixture.should_not_parse_url_in_group (15): ReleaseGroupParser.
//   - ParsedEpisodeInfoFixture.should_format_full_season (4) and
//     should_format_episode_with_first_season (1): ParsedEpisodeInfo.ToString and
//     SeasonNumbersFormatter, not ported.
//   - HashedReleaseFixture: the quality and release group assertions (QualityParser,
//     ReleaseGroupParser); the series title is asserted.
//   - Release group assertions in general: upstream checks ReleaseGroup, which is the
//     [SubGroup] when the pattern captured one and ReleaseGroupParser's result
//     otherwise. Here it is asserted against SubGroup when the expected group is the
//     leading [group] of the title or a SubGroup was captured; otherwise skipped.

package tv

import (
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/macklus/arrgo/internal/media/parse/arr"
)

// qualityStub stands in for QualityParser.ParseQualityName(x).Quality != Unknown.
var qualityStub = regexp.MustCompile(`(?i)(^|[^a-z0-9])(480p|576p|720p|1080p|1080i|2160p|hdtv|sdtv|pdtv|dsr|web-?dl|webrip|web|blu-?ray|bdrip|brrip|dvd|dvdrip)([^a-z0-9]|$)`)

func TestMain(m *testing.M) {
	QualityKnown = qualityStub.MatchString
	os.Exit(m.Run())
}

type upstreamCases map[string]map[string][][]any

func loadCases(t *testing.T) upstreamCases {
	t.Helper()
	b, err := os.ReadFile("testdata/sonarr_cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var c upstreamCases
	if err := json.Unmarshal(b, &c); err != nil {
		t.Fatal(err)
	}
	return c
}

func str(v any) string {
	if v == nil {
		return ""
	}
	return v.(string)
}

func num(v any) int { return int(v.(float64)) }

func ints(v any) []int {
	var out []int
	for _, x := range v.([]any) {
		out = append(out, num(x))
	}
	return out
}

// replaceUnicode is XmlCleaner.ReplaceUnicode: it drops characters outside
// [\x09\x0A\x0D\u0020-\uD7FF\uE000-\uFFFD] (astral characters are surrogate pairs in .NET).
func replaceUnicode(s string) string {
	return strings.Map(func(r rune) rune {
		if r == 0x09 || r == 0x0A || r == 0x0D || (r >= 0x20 && r <= 0xD7FF) || (r >= 0xE000 && r <= 0xFFFD) {
			return r
		}
		return -1
	}, s)
}

// asOsAgnostic is the test helper AsOsAgnostic on Linux.
func asOsAgnostic(p string) string {
	if len(p) > 2 && p[1] == ':' {
		p = "/" + strings.ReplaceAll(p, ":", "")
	}
	return strings.ReplaceAll(p, `\`, "/")
}

type check struct {
	t     *testing.T
	title string
	info  *EpisodeInfo
}

func parse(t *testing.T, title string) check {
	t.Helper()
	info, _ := Default().ParseTitle(title)
	return check{t: t, title: title, info: info}
}

func (c check) notNil() bool {
	c.t.Helper()
	if c.info == nil {
		c.t.Fatalf("ParseTitle(%q) = nil", c.title)
		return false
	}
	return true
}

func (c check) eq(field string, got, want any) {
	c.t.Helper()
	if fmt.Sprint(got) != fmt.Sprint(want) {
		c.t.Errorf("%q: %s = %v, want %v (pattern %q)", c.title, field, got, want, c.pattern())
	}
}

func (c check) pattern() string {
	if c.info == nil {
		return ""
	}
	return c.info.Pattern
}

func (c check) seriesTitle(want string) { c.t.Helper(); c.eq("SeriesTitle", c.info.SeriesTitle, want) }
func (c check) seasons(want ...int)     { c.t.Helper(); c.eq("Seasons", c.info.Seasons, want) }
func (c check) fullSeason(want bool)    { c.t.Helper(); c.eq("FullSeason", c.info.FullSeason, want) }
func (c check) noAbsolute()             { c.t.Helper(); c.eq("Absolute", c.info.Absolute, []int{}) }
func (c check) noEpisodes()             { c.t.Helper(); c.eq("Episodes", c.info.Episodes, []int{}) }
func (c check) episodes(want []int) {
	c.t.Helper()
	c.eq("Episodes", sorted(c.info.Episodes), sorted(want))
}
func (c check) absolute(want []int) {
	c.t.Helper()
	c.eq("Absolute", sorted(c.info.Absolute), sorted(want))
}

// releaseGroup asserts the parts of upstream's ReleaseGroup this package owns.
func (c check) releaseGroup(want string) {
	c.t.Helper()
	t := strings.NewReplacer("【", "[", "】", "]").Replace(c.title)
	if strings.HasPrefix(t, "["+want+"]") || c.info.SubGroup != "" {
		c.eq("SubGroup", c.info.SubGroup, want)
	}
}

func sorted(s []int) []int {
	s = slices.Clone(s)
	slices.Sort(s)
	if s == nil {
		return []int{}
	}
	return s
}

func singleEpisode(c check, title string, season, episode int) {
	c.t.Helper()
	if !c.notNil() {
		return
	}
	c.eq("Episodes", c.info.Episodes, []int{episode})
	c.seasons(season)
	c.seriesTitle(title)
	c.noAbsolute()
	c.fullSeason(false)
}

func TestUpstreamCases(t *testing.T) {
	all := loadCases(t)
	ran := 0
	for fixture, methods := range all {
		for method, cases := range methods {
			fn, ok := methodTests[fixture+"."+method]
			if !ok {
				if _, skip := skippedMethods[fixture+"."+method]; skip {
					continue
				}
				t.Errorf("no Go test for %s.%s", fixture, method)
				continue
			}
			for i, args := range cases {
				ran++
				t.Run(fmt.Sprintf("%s/%s/%03d", fixture, method, i), func(t *testing.T) { fn(t, args) })
			}
		}
	}
	t.Logf("%d upstream cases run", ran)
}

var skippedMethods = map[string]string{
	"ParserFixture.should_parse_quality_from_extension":                             "QualityParser",
	"ParserFixture.should_parse_language_after_parsing_title":                       "LanguageParser",
	"SeasonTitleParserFixture.should_populate_the_fields_the_decision_engine_reads": "quality and languages",
	"UrlFixture.should_not_parse_url_in_group":                                      "ReleaseGroupParser",
	"ParsedEpisodeInfoFixture.should_format_full_season":                            "ToString/SeasonNumbersFormatter",
}

var methodTests = map[string]func(t *testing.T, a []any){
	// SingleEpisodeParserFixture
	"SingleEpisodeParserFixture.should_parse_single_episode": func(t *testing.T, a []any) {
		singleEpisode(parse(t, str(a[0])), str(a[1]), num(a[2]), num(a[3]))
	},
	"SingleEpisodeParserFixture.should_parse_japanese_variety_show_format": func(t *testing.T, a []any) {
		singleEpisode(parse(t, str(a[0])), str(a[1]), num(a[2]), num(a[3]))
	},
	"SingleEpisodeParserFixture.should_parse_decimal_number_as_special": func(t *testing.T, a []any) {
		c := parse(t, str(a[0]))
		singleEpisode(c, str(a[1]), num(a[2]), num(a[3]))
		c.eq("Special", c.info.Special, true)
	},
	"SingleEpisodeParserFixture.should_parse_split_episode": func(t *testing.T, a []any) {
		c := parse(t, str(a[0]))
		singleEpisode(c, str(a[1]), num(a[2]), num(a[3]))
		c.eq("IsSplitEpisode", c.info.IsSplitEpisode, true)
	},

	// MultiEpisodeParserFixture
	"MultiEpisodeParserFixture.should_parse_multiple_episodes": func(t *testing.T, a []any) {
		c := parse(t, str(a[0]))
		if !c.notNil() {
			return
		}
		c.seasons(num(a[2]))
		c.episodes(ints(a[3]))
		c.seriesTitle(str(a[1]))
		c.noAbsolute()
		c.fullSeason(false)
	},

	// AbsoluteEpisodeNumberParserFixture
	"AbsoluteEpisodeNumberParserFixture.should_parse_absolute_numbers": func(t *testing.T, a []any) {
		c := parse(t, str(a[0]))
		if !c.notNil() {
			return
		}
		c.eq("Absolute", c.info.Absolute, []int{num(a[2])})
		c.seasons(num(a[3]))
		ep := 0
		if len(c.info.Episodes) > 1 {
			t.Errorf("%q: more than one episode %v", c.title, c.info.Episodes)
		} else if len(c.info.Episodes) == 1 {
			ep = c.info.Episodes[0]
		}
		c.eq("Episode", ep, num(a[4]))
		c.seriesTitle(str(a[1]))
		c.fullSeason(false)
	},
	"AbsoluteEpisodeNumberParserFixture.should_parse_absolute_specials": func(t *testing.T, a []any) {
		c := parse(t, str(a[0]))
		if !c.notNil() {
			return
		}
		c.eq("Absolute", c.info.Absolute, []int{num(a[2])})
		c.seasons(0)
		c.noEpisodes()
		c.seriesTitle(str(a[1]))
		c.fullSeason(false)
		c.eq("Special", c.info.Special, true)
	},
	"AbsoluteEpisodeNumberParserFixture.should_parse_absolute_specials_without_absolute_number": func(t *testing.T, a []any) {
		c := parse(t, str(a[0]))
		if !c.notNil() {
			return
		}
		c.noAbsolute()
		c.seasons(0)
		c.noEpisodes()
		c.seriesTitle(str(a[1]))
		c.fullSeason(false)
		c.eq("Special", c.info.Special, true)
	},
	"AbsoluteEpisodeNumberParserFixture.should_parse_multi_episode_absolute_numbers": func(t *testing.T, a []any) {
		c := parse(t, str(a[0]))
		if !c.notNil() {
			return
		}
		c.absolute(intRange(num(a[2]), num(a[3])-num(a[2])+1))
		c.seriesTitle(str(a[1]))
		c.fullSeason(false)
	},
	"AbsoluteEpisodeNumberParserFixture.should_parse_anime_season_packs": func(t *testing.T, a []any) {
		c := parse(t, str(a[0]))
		if !c.notNil() {
			return
		}
		c.noAbsolute()
		c.seriesTitle(str(a[1]))
		c.fullSeason(true)
		c.seasons(num(a[2]))
	},
	"AbsoluteEpisodeNumberParserFixture.should_handle_anime_recap_numbering": func(t *testing.T, a []any) {
		c := parse(t, str(a[0]))
		if !c.notNil() {
			return
		}
		c.seriesTitle(str(a[1]))
		c.noAbsolute()
		c.eq("SpecialAbsolute", c.info.SpecialAbsolute, []float64{a[2].(float64)})
		c.fullSeason(false)
	},
	"AbsoluteEpisodeNumberParserFixture.should_handle_ambiguously_named_anime_files_in_batch_release": func(t *testing.T, a []any) {
		p := asOsAgnostic(`C:\Test`) + "/" + str(a[0]) + "/" + str(a[1])
		info, _ := Default().ParsePath(p)
		c := check{t: t, title: p, info: info}
		if !c.notNil() {
			return
		}
		c.eq("Absolute", c.info.Absolute, []int{num(a[3])})
		c.seasons(0)
		c.noEpisodes()
		c.seriesTitle(str(a[2]))
		c.fullSeason(false)
	},
	"AbsoluteEpisodeNumberParserFixture.should_parse_absolute_followed_by_standard_as_standard": func(t *testing.T, a []any) {
		c := parse(t, str(a[0]))
		if !c.notNil() {
			return
		}
		c.eq("Episodes", c.info.Episodes, []int{num(a[4])})
		c.seasons(num(a[3]))
		c.seriesTitle(str(a[1]))
		c.eq("SpecialAbsolute", c.info.SpecialAbsolute, []float64{a[2].(float64)})
		c.noAbsolute()
		c.fullSeason(false)
	},

	// DailyEpisodeParserFixture
	"DailyEpisodeParserFixture.should_parse_daily_episode": func(t *testing.T, a []any) {
		daily(parse(t, str(a[0])), str(a[1]), num(a[2]), num(a[3]), num(a[4]))
	},
	"DailyEpisodeParserFixture.should_parse_daily_episode_using_short_month_format": func(t *testing.T, a []any) {
		daily(parse(t, str(a[0])), str(a[1]), num(a[2]), num(a[3]), num(a[4]))
	},
	"DailyEpisodeParserFixture.should_parse_daily_episode_with_multiple_parts": func(t *testing.T, a []any) {
		c := parse(t, str(a[0]))
		daily(c, str(a[1]), num(a[2]), num(a[3]), num(a[4]))
		if c.info != nil {
			c.eq("DailyPart", c.info.DailyPart, num(a[5]))
		}
	},
	"DailyEpisodeParserFixture.should_not_accept_ancient_daily_series": func(t *testing.T, a []any) {
		title := expand(str(a[0]), "1950", "10", "14")
		isNil(t, title)
	},
	"DailyEpisodeParserFixture.should_accept_dates_within_future_limit": func(t *testing.T, a []any) {
		d := time.Now().AddDate(0, 0, 2)
		title := expand(str(a[0]), fmt.Sprint(d.Year()), fmt.Sprintf("%02d", d.Month()), fmt.Sprintf("%02d", d.Day()))
		c := parse(t, title)
		if !c.notNil() {
			return
		}
		c.eq("AirDate", c.info.AirDate, d.Format("2006-01-02"))
	},
	"DailyEpisodeParserFixture.should_parse_episodes_released_before_their_air_date": func(t *testing.T, a []any) {
		d := time.Now().AddDate(0, 0, num(a[0]))
		c := parse(t, fmt.Sprintf("A.Talk.Show.%s.1080p.WEB-DL.H264-Sonarr", d.Format("2006.01.02")))
		if !c.notNil() {
			return
		}
		c.eq("AirDate", c.info.AirDate, d.Format("2006-01-02"))
	},
	"DailyEpisodeParserFixture.should_not_parse_dates_beyond_future_limit": func(t *testing.T, a []any) {
		d := time.Now().AddDate(0, 0, num(a[0]))
		isNil(t, fmt.Sprintf("A.Talk.Show.%s.1080p.WEB-DL.H264-Sonarr", d.Format("2006.01.02")))
	},
	"DailyEpisodeParserFixture.should_not_parse_ambiguous_daily_episode": func(t *testing.T, a []any) {
		isNil(t, str(a[0]))
	},

	// SeasonParserFixture
	"SeasonParserFixture.should_parse_full_season_release": func(t *testing.T, a []any) {
		seasonPack(parse(t, str(a[0])), str(a[1]), num(a[2]))
	},
	"SeasonParserFixture.should_parse_season_extras": func(t *testing.T, a []any) {
		c := parse(t, str(a[0]))
		seasonPack(c, str(a[1]), num(a[2]))
		if c.info != nil {
			c.eq("IsSeasonExtra", c.info.IsSeasonExtra, true)
		}
	},
	"SeasonParserFixture.should_parse_season_subpack": func(t *testing.T, a []any) {
		c := parse(t, str(a[0]))
		seasonPack(c, str(a[1]), num(a[2]))
		if c.info != nil {
			c.eq("IsSeasonExtra", c.info.IsSeasonExtra, true)
		}
	},
	"SeasonParserFixture.should_parse_partial_season_release": func(t *testing.T, a []any) {
		c := parse(t, str(a[0]))
		if !c.notNil() {
			return
		}
		c.seasons(num(a[2]))
		c.seriesTitle(str(a[1]))
		c.noEpisodes()
		c.noAbsolute()
		c.fullSeason(false)
		c.eq("IsPartialSeason", c.info.IsPartialSeason, true)
		c.eq("SeasonPart", c.info.SeasonPart, num(a[3]))
	},
	"SeasonParserFixture.should_parse_multi_season_release": func(t *testing.T, a []any) {
		c := parse(t, str(a[0]))
		if !c.notNil() {
			return
		}
		c.seriesTitle(str(a[1]))
		c.noEpisodes()
		c.noAbsolute()
		c.fullSeason(true)
		c.eq("IsPartialSeason", c.info.IsPartialSeason, false)
		c.eq("IsMultiSeason", c.info.IsMultiSeason(), true)
		c.eq("Seasons", c.info.Seasons, ints(a[2]))
	},
	"SeasonParserFixture.should_not_be_multi_season_for_a_single_season_release": func(t *testing.T, a []any) {
		c := parse(t, str(a[0]))
		if !c.notNil() {
			return
		}
		c.eq("IsMultiSeason", c.info.IsMultiSeason(), false)
		c.seasons(num(a[1]))
	},

	// MiniSeriesEpisodeParserFixture
	"MiniSeriesEpisodeParserFixture.should_parse_mini_series_episode": func(t *testing.T, a []any) {
		singleEpisode(parse(t, str(a[0])), str(a[1]), 1, num(a[2]))
	},
	"MiniSeriesEpisodeParserFixture.should_parse_korean_series_episode": func(t *testing.T, a []any) {
		singleEpisode(parse(t, str(a[0])), str(a[1]), 1, num(a[2]))
	},

	// CrapParserFixture
	"CrapParserFixture.should_not_parse_crap":                             func(t *testing.T, a []any) { isNil(t, str(a[0])) },
	"CrapParserFixture.should_not_parse_file_name_without_proper_spacing": func(t *testing.T, a []any) { isNil(t, str(a[0])) },
	"CrapParserFixture.should_not_parse_invalid_release_name":             func(t *testing.T, a []any) { isNil(t, str(a[0])) },
	"CrapParserFixture.should_not_parse_special_with_part_number":         func(t *testing.T, a []any) { isNil(t, str(a[0])) },
	"CrapParserFixture.should_parse_unknown_formats_without_error": func(t *testing.T, a []any) {
		parse(t, str(a[0])).notNil()
	},
	"CrapParserFixture.should_not_parse_random": func(t *testing.T, a []any) {
		const charset = "0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"
		length := num(a[0])
		for range 500 {
			b := make([]byte, length)
			for i := range b {
				b[i] = charset[rand.IntN(len(charset))]
			}
			isNil(t, string(b))
		}
	},

	// PathParserFixture
	"PathParserFixture.should_parse_from_path": func(t *testing.T, a []any) {
		p := asOsAgnostic(str(a[0]))
		info, _ := Default().ParsePath(p)
		c := check{t: t, title: p, info: info}
		if !c.notNil() {
			return
		}
		c.eq("Episodes", c.info.Episodes, []int{num(a[2])})
		c.seasons(num(a[1]))
		c.noAbsolute()
		c.fullSeason(false)
	},
	"PathParserFixture.should_parse_multi_episode_from_path": func(t *testing.T, a []any) {
		p := asOsAgnostic(str(a[0]))
		info, _ := Default().ParsePath(p)
		c := check{t: t, title: p, info: info}
		if !c.notNil() {
			return
		}
		c.seriesTitle(str(a[1]))
		c.seasons(num(a[2]))
		c.episodes(ints(a[3]))
		c.noAbsolute()
		c.fullSeason(false)
	},

	// SubGroupParserFixture
	"SubGroupParserFixture.should_parse_sub_group_from_title_as_release_group": func(t *testing.T, a []any) {
		c := parse(t, str(a[0]))
		if c.notNil() {
			c.releaseGroup(str(a[1]))
		}
	},

	// UnicodeReleaseParserFixture
	"UnicodeReleaseParserFixture.should_parse_chinese_anime_releases":                unicodeAbsolute,
	"UnicodeReleaseParserFixture.should_parse_chinese_anime_season_episode_releases": unicodeAbsolute,
	"UnicodeReleaseParserFixture.should_parse_unbracketed_chinese_anime_releases":    unicodeAbsolute,
	"UnicodeReleaseParserFixture.should_parse_false_positive_chinese_anime_releases": unicodeAbsolute,
	"UnicodeReleaseParserFixture.should_parse_chinese_multiepisode_releases": func(t *testing.T, a []any) {
		c := parse(t, replaceUnicode(str(a[0])))
		if !c.notNil() {
			return
		}
		c.releaseGroup(str(a[2]))
		c.absolute(ints(a[3]))
		c.seriesTitle(str(a[1]))
		c.fullSeason(false)
	},
	"UnicodeReleaseParserFixture.should_parse_gm_team_releases_and_files": func(t *testing.T, a []any) {
		c := parse(t, str(a[0]))
		if !c.notNil() {
			return
		}
		c.eq("Absolute", c.info.Absolute, []int{num(a[2])})
		c.seriesTitle(str(a[1]))
		c.fullSeason(false)
		c.releaseGroup("GM-Team")
	},
	"UnicodeReleaseParserFixture.should_parse_unicode_digits": func(t *testing.T, a []any) {
		c := parse(t, str(a[0]))
		if !c.notNil() {
			return
		}
		c.seriesTitle(str(a[1]))
		c.eq("Absolute", c.info.Absolute, []int{num(a[2])})
		c.eq("SpecialAbsolute", c.info.SpecialAbsolute, []float64{})
		c.fullSeason(false)
	},
	"UnicodeReleaseParserFixture.should_parse_full_season_releases": func(t *testing.T, a []any) {
		c := parse(t, replaceUnicode(str(a[0])))
		if !c.notNil() {
			return
		}
		c.releaseGroup(str(a[2]))
		c.noEpisodes()
		c.noAbsolute()
		c.seriesTitle(str(a[1]))
		c.fullSeason(true)
		c.seasons(num(a[3]))
	},
	"UnicodeReleaseParserFixture.should_parse_multi_episode_release": func(t *testing.T, a []any) {
		c := parse(t, replaceUnicode(str(a[0])))
		if !c.notNil() {
			return
		}
		c.seasons(num(a[3]))
		c.episodes(ints(a[4]))
		c.seriesTitle(str(a[1]))
		c.noAbsolute()
		c.fullSeason(false)
	},

	// AnimeMetadataParserFixture
	"AnimeMetadataParserFixture.should_parse_releasegroup_and_hash": func(t *testing.T, a []any) {
		c := parse(t, str(a[0]))
		if !c.notNil() {
			return
		}
		c.releaseGroup(str(a[1]))
		c.eq("ReleaseHash", c.info.ReleaseHash, str(a[2]))
	},
	"AnimeMetadataParserFixture.should_parse_release_hashes_with_10b_or_8b": func(t *testing.T, a []any) {
		c := parse(t, str(a[0]))
		if !c.notNil() {
			return
		}
		c.eq("ReleaseHash", c.info.ReleaseHash, str(a[1]))
	},

	// NormalizeSeriesTitleFixture
	"NormalizeSeriesTitleFixture.should_normalize_series_title":                              cleanEq,
	"NormalizeSeriesTitleFixture.should_remove_special_characters_and_casing":                cleanEq,
	"NormalizeSeriesTitleFixture.should_not_remove_from_the_beginning_of_the_title":          cleanEq,
	"NormalizeSeriesTitleFixture.should_replace_percent_sign_with_percent_following_numbers": cleanEq,
	"NormalizeSeriesTitleFixture.should_remove_common_words_from_middle_of_title": func(t *testing.T, a []any) {
		cleanFormats(t, str(a[0]), []string{"word.%s.word", "word %s word", "word-%s-word"}, "wordword")
	},
	"NormalizeSeriesTitleFixture.should_not_remove_common_words_from_end_of_title": func(t *testing.T, a []any) {
		w := str(a[0])
		cleanFormats(t, w, []string{"word.word.%s", "word-word-%s", "word-word %s"}, "wordword"+strings.ToLower(w))
	},
	"NormalizeSeriesTitleFixture.should_not_remove_common_words_in_the_middle_of_word": func(t *testing.T, a []any) {
		w := str(a[0])
		cleanFormats(t, w, []string{"word.%sword", "word %sword", "word-%sword", "word%s.word", "word%s-word", "word%s-word"}, "word"+strings.ToLower(w)+"word")
	},
	"NormalizeSeriesTitleFixture.should_not_clean_word_from_beginning_of_string": func(t *testing.T, a []any) {
		w := str(a[0])
		cleanFormats(t, w, []string{"%s.word.word", "%s-word-word", "%s word word"}, w+"wordword")
	},

	// SeasonTitleParserFixture
	"SeasonTitleParserFixture.should_return_the_title_when_there_is_no_season_or_episode": func(t *testing.T, a []any) {
		info, ok := ParseSeasonTitle(str(a[0]))
		if !ok {
			t.Fatalf("ParseSeasonTitle(%q) = nil", str(a[0]))
		}
		c := check{t: t, title: str(a[0]), info: info}
		c.seriesTitle(str(a[1]))
		c.fullSeason(true)
		c.eq("IsSeasonTitle", info.IsSeasonTitle, true)
		c.eq("Seasons", info.Seasons, []int{})
		c.noEpisodes()
		c.noAbsolute()
	},
	"SeasonTitleParserFixture.should_not_return_a_title_when_stripping_leaves_metadata": func(t *testing.T, a []any) {
		if _, ok := ParseSeasonTitle(str(a[0])); ok {
			t.Errorf("ParseSeasonTitle(%q) should be nil", str(a[0]))
		}
	},
	"SeasonTitleParserFixture.should_not_return_a_title_for_an_extra": func(t *testing.T, a []any) {
		if _, ok := ParseSeasonTitle(str(a[0])); ok {
			t.Errorf("ParseSeasonTitle(%q) should be nil", str(a[0]))
		}
	},
	"SeasonTitleParserFixture.should_not_flag_a_release_the_regexes_can_parse": func(t *testing.T, a []any) {
		c := parse(t, str(a[0]))
		if c.notNil() {
			c.eq("IsSeasonTitle", c.info.IsSeasonTitle, false)
		}
	},
	"SeasonTitleParserFixture.should_leave_parse_title_rejecting_what_it_rejects_today": func(t *testing.T, a []any) {
		isNil(t, str(a[0]))
	},

	// ParserFixture
	"ParserFixture.should_parse_series_name": func(t *testing.T, a []any) {
		got := CleanSeriesTitle(Default().ParseSeriesName(str(a[0])))
		if want := CleanSeriesTitle(str(a[1])); got != want {
			t.Errorf("ParseSeriesName(%q) cleaned = %q, want %q", str(a[0]), got, want)
		}
	},
	"ParserFixture.should_parse_series_title_info": func(t *testing.T, a []any) {
		c := parse(t, str(a[0]))
		if !c.notNil() {
			return
		}
		year := 0
		if len(a) > 2 {
			year = num(a[2])
		}
		c.eq("TitleWithoutYear", c.info.SeriesTitleInfo.TitleWithoutYear, str(a[1]))
		c.eq("Year", c.info.SeriesTitleInfo.Year, year)
	},
	"ParserFixture.should_clean_up_invalid_path_characters": func(t *testing.T, a []any) {
		Default().ParseTitle(str(a[0]))
	},
	"ParserFixture.should_remove_request_info_from_title": func(t *testing.T, a []any) {
		c := parse(t, str(a[0]))
		if c.notNil() {
			c.seriesTitle(str(a[1]))
		}
	},
	"ParserFixture.should_parse_releasetitle": func(t *testing.T, a []any) {
		c := parse(t, str(a[0]))
		if c.notNil() {
			c.eq("ReleaseTitle", c.info.ReleaseTitle, str(a[1]))
		}
	},
	"ParserFixture.should_parse_multiple_series_titles": func(t *testing.T, a []any) {
		c := parse(t, str(a[0]))
		if !c.notNil() {
			return
		}
		var want []string
		for _, v := range a[1:] {
			want = append(want, str(v))
		}
		got := slices.Clone(c.info.SeriesTitleInfo.AllTitles)
		slices.Sort(got)
		slices.Sort(want)
		c.eq("AllTitles", got, want)
	},

	// NormalizeEpisodeTitleFixture
	"NormalizeEpisodeTitleFixture.should_normalize_episode_title": func(t *testing.T, a []any) {
		if got := NormalizeEpisodeTitle(str(a[0])); got != str(a[1]) {
			t.Errorf("NormalizeEpisodeTitle(%q) = %q, want %q", str(a[0]), got, str(a[1]))
		}
	},

	// IsPossibleSpecialEpisodeFixture
	"IsPossibleSpecialEpisodeFixture.IsPossibleSpecialEpisode_should_be_true":                       possibleSpecial(true),
	"IsPossibleSpecialEpisodeFixture.IsPossibleSpecialEpisode_should_be_true_if_e00_special":        possibleSpecial(true),
	"IsPossibleSpecialEpisodeFixture.IsPossibleSpecialEpisode_should_be_false_for_Special_in_title": possibleSpecial(false),

	// ParsedEpisodeInfoFixture
	"ParsedEpisodeInfoFixture.should_get_release_type": func(t *testing.T, a []any) {
		c := parse(t, str(a[0]))
		if !c.notNil() {
			return
		}
		want := map[string]ReleaseType{
			"ReleaseType.Unknown":         ReleaseUnknown,
			"ReleaseType.SingleEpisode":   ReleaseSingleEpisode,
			"ReleaseType.MultiEpisode":    ReleaseMultiEpisode,
			"ReleaseType.SeasonPack":      ReleaseSeasonPack,
			"ReleaseType.MultiSeasonPack": ReleaseMultiSeasonPack,
		}[a[1].(map[string]any)["enum"].(string)]
		c.eq("ReleaseType", c.info.ReleaseType(), want)
	},

	// UrlFixture
	"UrlFixture.should_not_parse_url_in_name": func(t *testing.T, a []any) {
		got := CleanSeriesTitle(Default().ParseSeriesName(str(a[0])))
		if want := CleanSeriesTitle(str(a[1])); got != want {
			t.Errorf("ParseSeriesName(%q) cleaned = %q, want %q", str(a[0]), got, want)
		}
	},
}

func unicodeAbsolute(t *testing.T, a []any) {
	c := parse(t, replaceUnicode(str(a[0])))
	if !c.notNil() {
		return
	}
	c.releaseGroup(str(a[2]))
	c.eq("Absolute", c.info.Absolute, []int{num(a[3])})
	c.seriesTitle(str(a[1]))
	c.fullSeason(false)
}

func possibleSpecial(want bool) func(t *testing.T, a []any) {
	return func(t *testing.T, a []any) {
		c := parse(t, str(a[0]))
		if c.notNil() {
			c.eq("IsPossibleSpecialEpisode", c.info.IsPossibleSpecialEpisode(), want)
		}
	}
}

func cleanEq(t *testing.T, a []any) {
	if got := CleanSeriesTitle(str(a[0])); got != str(a[1]) {
		t.Errorf("CleanSeriesTitle(%q) = %q, want %q", str(a[0]), got, str(a[1]))
	}
}

func cleanFormats(t *testing.T, word string, formats []string, want string) {
	t.Helper()
	for _, f := range formats {
		dirty := fmt.Sprintf(f, word)
		if got := CleanSeriesTitle(dirty); got != want {
			t.Errorf("CleanSeriesTitle(%q) = %q, want %q", dirty, got, want)
		}
	}
}

func daily(c check, title string, y, m, d int) {
	c.t.Helper()
	if !c.notNil() {
		return
	}
	c.seriesTitle(title)
	c.eq("AirDate", c.info.AirDate, fmt.Sprintf("%04d-%02d-%02d", y, m, d))
	c.noEpisodes()
	c.noAbsolute()
	c.fullSeason(false)
}

func seasonPack(c check, title string, season int) {
	c.t.Helper()
	if !c.notNil() {
		return
	}
	c.seasons(season)
	c.seriesTitle(title)
	c.noEpisodes()
	c.noAbsolute()
	c.fullSeason(true)
}

func isNil(t *testing.T, title string) {
	t.Helper()
	if info, ok := Default().ParseTitle(title); ok {
		t.Errorf("ParseTitle(%q) should be nil, got %+v (pattern %q)", title, *info, info.Pattern)
	}
}

func expand(s, year, month, day string) string {
	return strings.NewReplacer("{year}", year, "{month}", month, "{day}", day).Replace(s)
}

// HashedReleaseFixture (TestCaseSource): only the series title is in scope.
var hashedReleaseCases = []struct{ path, title string }{
	{`C:\Test\Some.Hashed.Release.S01E01.720p.WEB-DL.AAC2.0.H.264-Mercury\0e895c37245186812cb08aab1529cf8ee389dd05.mkv`, "Some Hashed Release"},
	{`C:\Test\0e895c37245186812cb08aab1529cf8ee389dd05\Some.Hashed.Release.S01E01.720p.WEB-DL.AAC2.0.H.264-Mercury.mkv`, "Some Hashed Release"},
	{`C:\Test\Fake.Dir.S01E01-Test\yrucreM-462.H.0.2CAA.LD-BEW.p027.10E10S.esaeleR.dehsaH.emoS.mkv`, "Some Hashed Release"},
	{`C:\Test\Fake.Dir.S01E01-Test\yrucreM-LN 1.5DD LD-BEW P0801 10E10S esaeleR dehsaH emoS.mkv`, "Some Hashed Release"},
	{`C:\Test\Title.S01E10.DVDRip.XviD-SONARR\AHFMZXGHEWD660.mkv`, "Title"},
	{`C:\Test\Show Title.S02E12.1080p.BluRay.x264-SONARR\Backup_72023S02-12.mkv`, "Show Title"},
	{`C:\Test\Title S04E08 Chupacabra 720p WEB-DL DD5 1 H 264-ECI\123.mkv`, "Title"},
	{`C:\Test\Title S04E08 Chupacabra 720p WEB-DL DD5 1 H 264-ECI\abc.mkv`, "Title"},
	{`C:\Test\Title S04E08 Chupacabra 720p WEB-DL DD5 1 H 264-ECI\b00bs.mkv`, "Title"},
	{`C:\Test\The.Show.Title.S02E23.720p.HDTV.x264-NZBgeek/cgajsofuejsa501.mkv`, "The Show Title"},
	{`C:\Test\Show.Title.S03E04.1080p.WEB-DL.DD5.1.H264-RARBG\170424_26.mkv`, "Show Title"},
	{`C:\Test\XxQVHK4GJMP3n2dLpmhW\XxQVHK4GJMP3n2dLpmhW\MKV\010E70S.nuF.fo.snoS.mkv`, "Sons of Fun"},
	{`50E50S.denorD.mkv`, "Droned"},
	{`C:\Test\XxQVHK4GJMP3n2dLpmhW\XxQVHK4GJMP3n2dLpmhW\50E50S.denorD.mkv`, "Droned"},
	{`C:\Test\Series.Title.S02E24.720p.HDTV.H.264\abc.xyz.af6021c37f7852.mkv`, "Series Title"},
	{`C:\Test\tv\Series.Title.S04E03.Episode.Name.1080p.AMZN.WEB-DL.DDP5.1.H.264-NTb\cwnOJYks5E2WP7zGuzPkdkRK3JkWw0.mkv`, "Series Title"},
	{`C:\Test\tv\Series.Title.2017.S04E07.Episode.Name.1080p.AMZN.WEB-DL.DDP5.1.H.264-NTb/s2e2fYzx5xJhuBjHn5ZXE07Ebi.mkv`, "Series Title 2017"},
	{`C:\Test\tv\Series.Title.S04E03.Episode.Name.1080p.AMZN.WEB-DL.DDP5.1.H.264-NTb\zM0vnVU1SoV4uwTihfzTHkYmJPBemgN3MqXG1fY.mkv`, "Series Title"},
	{`C:\Test\tv\Series.Title.2019.S02E02.The.Episode.of.Names.1080p.AMZN.WEB-DL.DDP5.1.H.264-NTb/46XuzmawYQeUBwNdH2Hw2996.mkv`, "Series Title 2019"},
	{`C:\Test\Fake.Dir.S01E01-Test\11E-20S seires.mkv`, "series"},
}

func TestHashedReleases(t *testing.T) {
	for _, tc := range hashedReleaseCases {
		p := asOsAgnostic(tc.path)
		info, ok := Default().ParsePath(p)
		if !ok {
			t.Errorf("ParsePath(%q) = nil", p)
			continue
		}
		if info.SeriesTitle != tc.title {
			t.Errorf("ParsePath(%q).SeriesTitle = %q, want %q (pattern %q)", p, info.SeriesTitle, tc.title, info.Pattern)
		}
	}
}

// Upstream [Test] methods without [TestCase] data.

func TestDailyEpisodeIntoSeasonZero(t *testing.T) {
	c := parse(t, "A.Late.Talk.Show.2010.10.11.Johnny.Knoxville.iTouch-MW")
	if c.notNil() {
		c.seasons(0)
	}
}

func TestNotParseSeasonFolders(t *testing.T) { isNil(t, "Season 3") }

func TestNotParseMD5(t *testing.T) {
	hash := "CRAPPY TEST SEED"
	for range 100 {
		sum := md5.Sum([]byte(hash))
		hash = strings.ToUpper(hex.EncodeToString(sum[:]))
		isNil(t, hash)
	}
}

func TestSeriesTitleInfo(t *testing.T) {
	info := parse(t, "Series.Title.S01E01.pilot.720p.hdtv").info.SeriesTitleInfo
	if info.Year != 0 || info.Title != info.TitleWithoutYear {
		t.Errorf("no year: %+v", info)
	}
	info = parse(t, "Series.Title.2004.S01E01.pilot.720p.hdtv").info.SeriesTitleInfo
	if info.Year != 2004 || info.Title != "Series Title 2004" || info.TitleWithoutYear != "Series Title" {
		t.Errorf("year: %+v", info)
	}
}

func TestCleanSeriesTitleSpecials(t *testing.T) {
	for in, want := range map[string]string{
		"Seri\u00E0es":   "seriaes",      // should_remove_accents_from_title
		"word.a.word":    "wordword",     // should_remove_a_from_middle_of_title
		"word a word":    "wordword",     //
		"word-a-word":    "wordword",     //
		"Series Title A": "seriestitlea", // should_not_clean_trailing_a
	} {
		if got := CleanSeriesTitle(in); got != want {
			t.Errorf("CleanSeriesTitle(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestEpisodeInfoModel(t *testing.T) {
	cases := []struct {
		name string
		info EpisodeInfo
		got  func(*EpisodeInfo) bool
		want bool
	}{
		{"not special without series title", EpisodeInfo{Episodes: []int{7}, Seasons: []int{1}}, (*EpisodeInfo).IsPossibleSpecialEpisode, false},
		{"special when episodes empty", EpisodeInfo{Seasons: []int{1}}, (*EpisodeInfo).IsPossibleSpecialEpisode, true},
		{"scene season special e00", EpisodeInfo{Seasons: []int{2}, Episodes: []int{0}}, (*EpisodeInfo).IsPossibleSceneSeasonSpecial, true},
		{"no scene season special in season 0", EpisodeInfo{Seasons: []int{0}, Episodes: []int{0}}, (*EpisodeInfo).IsPossibleSceneSeasonSpecial, false},
		{"no scene season special without season", EpisodeInfo{Seasons: []int{}, Episodes: []int{0}}, (*EpisodeInfo).IsPossibleSceneSeasonSpecial, false},
		{"not special without season or title", EpisodeInfo{Seasons: []int{}, Episodes: []int{7}}, (*EpisodeInfo).IsPossibleSpecialEpisode, false},
		{"special in season 0 without title", EpisodeInfo{Seasons: []int{0}, Episodes: []int{7}}, (*EpisodeInfo).IsPossibleSpecialEpisode, true},
	}
	for _, tc := range cases {
		if got := tc.got(&tc.info); got != tc.want {
			t.Errorf("%s: got %v", tc.name, got)
		}
	}
}

func TestNewReportsBadPatterns(t *testing.T) {
	p, errs := New([]arr.Pattern{{Name: "bad", Expr: `(`}, TitlePatterns()[0]})
	if len(errs) != 1 || len(p.patterns) != 1 {
		t.Fatalf("errs=%v patterns=%d", errs, len(p.patterns))
	}
}

func TestPatternNamesUnique(t *testing.T) {
	seen := map[string]bool{}
	for _, p := range TitlePatterns() {
		if seen[p.Name] {
			t.Errorf("duplicate name %q", p.Name)
		}
		seen[p.Name] = true
	}
	if len(seen) != 109 {
		t.Errorf("%d patterns, want 109", len(seen))
	}
}
