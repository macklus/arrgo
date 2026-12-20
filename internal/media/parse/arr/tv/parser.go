// Ported from Sonarr (GPL-3.0): src/NzbDrone.Core/Parser/Parser.cs (ParseTitle,
// ParseMatchCollection, ValidateBeforeParsing, GetSubGroup, GetReleaseHash, ParseNumber,
// ParseDecimal, ConvertToNumerals, GetSeriesTitleInfo) and
// src/NzbDrone.Core/MediaFiles/FileExtensions.cs (RemoveFileExtension), commit
// a9236f8c8240f11fdc55a66b359a277e34677c4e.

// Package tv is a port of Sonarr's TV release-name parser: series title, seasons,
// episodes, absolute (anime) numbers, air dates and the flags Sonarr derives from them.
// Quality, languages and release groups are parsed by sibling packages.
package tv

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/dlclark/regexp2"
	"golang.org/x/text/unicode/norm"

	"github.com/macklus/arrgo/internal/media/parse/arr"
)

// Now is the clock used to reject air dates too far in the future (DateTime.Now
// upstream). Tests replace it.
var Now = time.Now

// QualityKnown reports whether QualityParser.ParseQualityName(name) yields a quality
// other than Unknown. ParseTitle uses it to strip a trailing "[1080p]"-style bracket.
// arrgo wires it to the quality package; until then nothing is stripped.
var QualityKnown = func(name string) bool { return false }

// Parser parses TV release names with an ordered list of title patterns.
type Parser struct {
	patterns []compiledPattern
}

type compiledPattern struct {
	name string
	re   *regexp2.Regexp
}

// New builds a parser from the given title patterns, in order. Patterns that do not
// compile are skipped and reported.
func New(patterns []arr.Pattern) (*Parser, []error) {
	p := &Parser{}
	var errs []error
	for _, pat := range patterns {
		re, err := pat.Compile()
		if err != nil {
			errs = append(errs, fmt.Errorf("pattern %q: %w", pat.Name, err))
			continue
		}
		p.patterns = append(p.patterns, compiledPattern{name: pat.Name, re: re})
	}
	return p, errs
}

var defaultParser = func() *Parser {
	p, errs := New(TitlePatterns())
	if len(errs) > 0 {
		panic(errors.Join(errs...))
	}
	return p
}()

// Default returns the parser built from TitlePatterns().
func Default() *Parser { return defaultParser }

// errInvalidDate is upstream's InvalidDateException: it stops the pattern loop.
var errInvalidDate = errors.New("invalid date")

// errParse stands for any other exception upstream (FormatException, overflow...),
// which the outer catch of ParseTitle turns into a null result.
var errParse = errors.New("parse error")

// ParseTitle is Parser.ParseTitle. The bool is false when upstream returns null.
func (p *Parser) ParseTitle(title string) (*EpisodeInfo, bool) {
	info := p.parseTitle(title)
	return info, info != nil
}

// ParseSeriesName is Parser.ParseSeriesName.
func (p *Parser) ParseSeriesName(title string) string {
	if info := p.parseTitle(title); info != nil {
		return info.SeriesTitle
	}
	return CleanSeriesTitle(title)
}

func (p *Parser) parseTitle(title string) *EpisodeInfo {
	if !validateBeforeParsing(title) {
		return nil
	}

	if arr.IsMatch(reversedTitleRegex, title) {
		title = reverseTitle(title)
	}

	releaseTitle := RemoveFileExtension(title)
	releaseTitle = strings.ReplaceAll(releaseTitle, "【", "[")
	releaseTitle = strings.ReplaceAll(releaseTitle, "】", "]")

	for _, r := range preSubstitutionRegex {
		releaseTitle = r.Replace(releaseTitle)
	}

	simpleTitle := simpleTitleRegex.Replace(releaseTitle)

	// TODO upstream: Quick fix stripping [url] - prefixes and postfixes.
	simpleTitle = websitePrefixRegex.Replace(simpleTitle)
	simpleTitle = websitePostfixRegex.Replace(simpleTitle)
	simpleTitle = cleanTorrentSuffixRegex.Replace(simpleTitle)

	simpleTitle = arr.ReplaceFunc(cleanQualityBracketsRegex, simpleTitle, func(m regexp2.Match) string {
		if QualityKnown(m.String()) {
			return ""
		}
		return m.String()
	})

	if m := arr.Match(sixDigitAirDateRegex, simpleTitle); m != nil {
		airYear := arr.Val(arr.Group(m, "airyear"))
		airMonth := arr.Val(arr.Group(m, "airmonth"))
		airDay := arr.Val(arr.Group(m, "airday"))
		if airMonth != "00" || airDay != "00" {
			fixedDate := fmt.Sprintf("20%s.%s.%s", airYear, airMonth, airDay)
			simpleTitle = strings.ReplaceAll(simpleTitle, arr.Val(arr.Group(m, "airdate")), fixedDate)
		}
	}

	for _, pat := range p.patterns {
		matches := arr.Matches(pat.re, simpleTitle)
		if len(matches) == 0 {
			continue
		}
		result, err := parseMatchCollection(matches, releaseTitle)
		if errors.Is(err, errInvalidDate) {
			break
		}
		if err != nil {
			// Upstream: the outer catch logs and returns null.
			return nil
		}
		if result == nil {
			continue
		}
		if result.FullSeason && containsIgnoreCase(result.ReleaseTokens, "Special") {
			result.FullSeason = false
			result.Special = true
		}
		result.SubGroup = getSubGroup(matches)
		result.ReleaseHash = getReleaseHash(matches)
		result.Pattern = pat.name
		return result
	}
	return nil
}

func reverseTitle(title string) string {
	without := []rune(RemoveFileExtension(title))
	slices.Reverse(without)
	rest := []rune(title)[len(without):]
	return string(without) + string(rest)
}

func containsIgnoreCase(s, sub string) bool {
	return strings.Contains(strings.ToLower(s), strings.ToLower(sub))
}

// RemoveFileExtension is FileExtensions.RemoveFileExtension: it drops a trailing media
// or usenet extension and keeps any other.
func RemoveFileExtension(title string) string {
	return arr.ReplaceFunc(fileExtensionRegex, title, func(m regexp2.Match) string {
		ext := strings.ToLower(m.String())
		if mediaFileExtensions[ext] || usenetExtensions[ext] {
			return ""
		}
		return m.String()
	})
}

// HasMultipleLanguages is Parser.HasMultipleLanguages.
func HasMultipleLanguages(title string) bool { return arr.IsMatch(multiRegex, title) }

func validateBeforeParsing(title string) bool {
	lower := strings.ToLower(title)
	if strings.Contains(lower, "password") && strings.Contains(lower, "yenc") {
		return false
	}
	if !strings.ContainsFunc(title, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) {
		return false
	}
	without := RemoveFileExtension(title)
	for _, re := range rejectHashedReleasesRegexes {
		if arr.IsMatch(re, without) {
			return false
		}
	}
	for _, re := range seasonFolderRegexes {
		if arr.IsMatch(re, without) {
			return false
		}
	}
	return true
}

func getSubGroup(matches []*regexp2.Match) string {
	return arr.Val(arr.Group(matches[0], "subgroup"))
}

func getReleaseHash(matches []*regexp2.Match) string {
	g := arr.Group(matches[0], "hash")
	if !arr.Ok(g) {
		return ""
	}
	v := strings.Trim(arr.Val(g), "[]()")
	if v == "1280x720" {
		return ""
	}
	return v
}

// captures returns the captures of a named group (empty when it did not match).
func captures(m *regexp2.Match, name string) []regexp2.Capture {
	g := arr.Group(m, name)
	if !arr.Ok(g) {
		return nil
	}
	return g.Captures
}

func capEnd(c regexp2.Capture) int { return c.Index + c.Length }

func parseMatchCollection(matches []*regexp2.Match, releaseTitle string) (*EpisodeInfo, error) {
	m0 := matches[0]
	seriesName := strings.NewReplacer(".", " ", "_", " ").Replace(arr.Val(arr.Group(m0, "title")))
	seriesName = strings.Trim(arr.Replace(requestInfoRegex, seriesName, ""), " ")

	airYear, _ := tryParseInt(arr.Val(arr.Group(m0, "airyear")))

	lastIdx := arr.EndIndex(arr.Group(m0, "title"))

	var result *EpisodeInfo

	if airYear < 1900 {
		result = newEpisodeInfo()
		result.ReleaseTitle = releaseTitle
		result.Seasons = []int{0}

		for _, m := range matches {
			episodeCaps := captures(m, "episode")
			absoluteCaps := captures(m, "absoluteepisode")

			// Allows use to return a list of 0 episodes (We can handle that as a full season release)
			if len(episodeCaps) > 0 {
				first, err := parseNumber(episodeCaps[0].String())
				if err != nil {
					return nil, err
				}
				last, err := parseNumber(episodeCaps[len(episodeCaps)-1].String())
				if err != nil {
					return nil, err
				}
				if first > last {
					return nil, nil
				}
				result.Episodes = intRange(first, last-first+1)
				lastIdx = max(lastIdx, capEnd(episodeCaps[len(episodeCaps)-1]))

				if arr.Ok(arr.Group(m, "special")) {
					result.Special = true
				}
				if arr.Ok(arr.Group(m, "splitepisode")) {
					result.IsSplitEpisode = true
				}
			}

			if len(absoluteCaps) > 0 {
				first, err := parseDecimal(absoluteCaps[0].String())
				if err != nil {
					return nil, err
				}
				last, err := parseDecimal(absoluteCaps[len(absoluteCaps)-1].String())
				if err != nil {
					return nil, err
				}
				if first > last {
					return nil, nil
				}
				if math.Mod(first, 1) != 0 || math.Mod(last, 1) != 0 {
					if len(absoluteCaps) != 1 {
						return nil, nil // Multiple matches not allowed for specials
					}
					result.SpecialAbsolute = []float64{first}
					result.Special = true
					lastIdx = max(lastIdx, capEnd(absoluteCaps[0]))
				} else {
					result.Absolute = intRange(int(first), int(last-first+1))
					if arr.Ok(arr.Group(m, "special")) {
						result.Special = true
					}
					lastIdx = max(lastIdx, capEnd(absoluteCaps[len(absoluteCaps)-1]))
				}
			}

			if len(episodeCaps) == 0 && len(absoluteCaps) == 0 {
				// Check to see if this is an "Extras" or "SUBPACK" release, if it is, set
				// IsSeasonExtra so they can be filtered out
				if strings.TrimSpace(arr.Val(arr.Group(m0, "extras"))) != "" {
					result.IsSeasonExtra = true
				}

				// Partial season packs will have a seasonpart group so they can be differentiated
				// from a full season/single episode release
				seasonPart := arr.Val(arr.Group(m0, "seasonpart"))
				switch {
				case strings.TrimSpace(seasonPart) != "":
					n, err := convertToInt32(seasonPart)
					if err != nil {
						return nil, err
					}
					result.SeasonPart = n
					result.IsPartialSeason = true
				case arr.Ok(arr.Group(m0, "special")):
					result.Special = true
				default:
					result.FullSeason = true
				}
			}

			if len(episodeCaps) == 2 {
				if ec := arr.Group(m0, "episodecount"); arr.Ok(ec) && episodeCaps[1].String() == arr.Val(ec) {
					result.Episodes = []int{}
					result.FullSeason = true
				}
			}
		}

		var seasons []int
		for _, c := range captures(m0, "season") {
			if n, ok := tryParseInt(c.String()); ok {
				seasons = append(seasons, n)
				lastIdx = max(lastIdx, capEnd(c))
			}
		}
		slices.Sort(seasons)
		seasons = slices.Compact(seasons)

		switch {
		case len(seasons) == 1 || len(seasons) > 2:
			result.Seasons = seasons
		case len(seasons) == 2:
			result.Seasons = intRange(seasons[0], seasons[1]-seasons[0]+1)
		case len(result.Absolute) == 0 && len(result.Episodes) > 0:
			// If no season was found and it's not an absolute only release it should be treated as a mini series and season 1
			result.Seasons = []int{1}
			result.IsMiniSeries = true
		}
	} else {
		// Try to Parse as a daily show
		var airMonth, airDay int

		am, ad := arr.Group(m0, "ambiguousairmonth"), arr.Group(m0, "ambiguousairday")
		switch {
		case arr.Ok(am) && arr.Ok(ad):
			month, err := convertToInt32(arr.Val(am))
			if err != nil {
				return nil, err
			}
			day, err := convertToInt32(arr.Val(ad))
			if err != nil {
				return nil, err
			}
			if day <= 12 && month <= 12 {
				// Ambiguous Date, cannot validate month and day
				return nil, errInvalidDate
			}
			airMonth, airDay = month, day
		case arr.Ok(arr.Group(m0, "shortairmonth")):
			month, ok := shortMonths[strings.ToLower(arr.Val(arr.Group(m0, "shortairmonth")))]
			if !ok {
				return nil, errInvalidDate
			}
			day, err := convertToInt32(arr.Val(arr.Group(m0, "airday")))
			if err != nil {
				return nil, err
			}
			airMonth, airDay = month, day
		default:
			month, err := convertToInt32(arr.Val(arr.Group(m0, "airmonth")))
			if err != nil {
				return nil, err
			}
			day, err := convertToInt32(arr.Val(arr.Group(m0, "airday")))
			if err != nil {
				return nil, err
			}
			airMonth, airDay = month, day
		}

		// Swap day and month if month is bigger than 12 (scene fail)
		if airMonth > 12 {
			airDay, airMonth = airMonth, airDay
		}

		airDate, ok := newDate(airYear, airMonth, airDay)
		if !ok {
			return nil, errInvalidDate
		}

		// Allow early releases, but reject dates too far in the future (most likely a parse error)
		now := Now()
		limit := time.Date(now.Year(), now.Month(), now.Day()+14, 0, 0, 0, 0, time.UTC)
		if airDate.After(limit) {
			return nil, errInvalidDate
		}

		// If the parsed air date is before 1970 and the title year wasn't matched (not a match for the Plex DVR format) throw an error
		if airDate.Before(time.Date(1970, 1, 1, 0, 0, 0, 0, time.UTC)) &&
			strings.TrimSpace(arr.Val(arr.Group(m0, "titleyear"))) == "" {
			return nil, errInvalidDate
		}

		lastIdx = max(lastIdx, arr.EndIndex(arr.Group(m0, "airyear")))
		lastIdx = max(lastIdx, arr.EndIndex(arr.Group(m0, "airmonth")))
		lastIdx = max(lastIdx, arr.EndIndex(arr.Group(m0, "airday")))

		result = newEpisodeInfo()
		result.ReleaseTitle = releaseTitle
		result.Seasons = []int{0}
		result.AirDate = airDate.Format("2006-01-02")

		if part := arr.Group(m0, "part"); arr.Ok(part) {
			n, err := convertToInt32(arr.Val(part))
			if err != nil {
				return nil, err
			}
			result.DailyPart = n
		}
	}

	// Match indexes are rune offsets into the simplified title; upstream applies them
	// to the release title as it is (UTF-16 offsets, the same for BMP text).
	rt := []rune(releaseTitle)
	if lastIdx < len(rt) {
		result.ReleaseTokens = string(rt[lastIdx:])
	} else {
		result.ReleaseTokens = releaseTitle
	}

	result.SeriesTitle = seriesName
	result.SeriesTitleInfo = seriesTitleInfo(result.SeriesTitle, m0)
	return result, nil
}

// newDate is `new DateTime(y, m, d)`: false when the date does not exist.
func newDate(y, m, d int) (time.Time, bool) {
	if y < 1 || y > 9999 || m < 1 || m > 12 || d < 1 {
		return time.Time{}, false
	}
	t := time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC)
	if t.Day() != d {
		return time.Time{}, false
	}
	return t, true
}

func intRange(start, count int) []int {
	out := make([]int, 0, max(count, 0))
	for i := range count {
		out = append(out, start+i)
	}
	return out
}

// GetSeriesTitleInfo is Parser.GetSeriesTitleInfo for a bare title (no match
// collection, so AllTitles only comes from TitleComponentsRegex).
func GetSeriesTitleInfo(title string) SeriesTitleInfo { return seriesTitleInfo(title, nil) }

func seriesTitleInfo(title string, m0 *regexp2.Match) SeriesTitleInfo {
	info := SeriesTitleInfo{Title: title}

	if m := arr.Match(yearInTitleRegex, title); m == nil {
		info.TitleWithoutYear = title
	} else {
		info.TitleWithoutYear = arr.Val(arr.Group(m, "title"))
		info.Year, _ = convertToInt32(arr.Val(arr.Group(m, "year")))
	}

	if mc := arr.Match(titleComponentsRegex, info.TitleWithoutYear); mc != nil {
		for _, c := range captures(mc, "title") {
			info.AllTitles = append(info.AllTitles, c.String())
		}
	} else if caps := captures(m0, "title"); len(caps) > 1 {
		r := strings.NewReplacer(".", " ", "_", " ")
		for _, c := range caps {
			info.AllTitles = append(info.AllTitles, r.Replace(c.String()))
		}
	}
	return info
}

// tryParseInt is C# int.TryParse (NumberStyles.Integer, ASCII digits, Int32 range).
func tryParseInt(s string) (int, bool) {
	s = strings.Trim(s, " \t\n\v\f\r")
	if s == "" {
		return 0, false
	}
	for i, r := range s {
		if (r == '-' || r == '+') && i == 0 {
			continue
		}
		if r < '0' || r > '9' {
			return 0, false
		}
	}
	n, err := strconv.ParseInt(s, 10, 32)
	if err != nil {
		return 0, false
	}
	return int(n), true
}

// convertToInt32 is Convert.ToInt32(string): an error stands for the exception.
func convertToInt32(s string) (int, error) {
	n, ok := tryParseInt(s)
	if !ok {
		return 0, fmt.Errorf("%w: %q isn't an Int32", errParse, s)
	}
	return n, nil
}

func parseNumber(value string) (int, error) {
	normalized := convertToNumerals(norm.NFKC.String(value))
	if n, ok := tryParseInt(normalized); ok {
		return n, nil
	}
	if n := slices.Index(numbers, strings.ToLower(value)); n != -1 {
		return n, nil
	}
	return 0, fmt.Errorf("%w: %s isn't a number", errParse, value)
}

func parseDecimal(value string) (float64, error) {
	normalized := strings.Trim(convertToNumerals(norm.NFKC.String(value)), " \t\n\v\f\r")
	if isFloatLiteral(normalized) {
		if f, err := strconv.ParseFloat(normalized, 64); err == nil {
			return f, nil
		}
	}
	return 0, fmt.Errorf("%w: %s isn't a number", errParse, value)
}

// isFloatLiteral accepts what decimal.TryParse(NumberStyles.Float) accepts and rejects
// strconv extras (inf, nan, hex, underscores).
func isFloatLiteral(s string) bool {
	i := 0
	if i < len(s) && (s[i] == '+' || s[i] == '-') {
		i++
	}
	digits := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
		digits++
	}
	if i < len(s) && s[i] == '.' {
		i++
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
			digits++
		}
	}
	if digits == 0 {
		return false
	}
	if i < len(s) && (s[i] == 'e' || s[i] == 'E') {
		i++
		if i < len(s) && (s[i] == '+' || s[i] == '-') {
			i++
		}
		exp := 0
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
			exp++
		}
		if exp == 0 {
			return false
		}
	}
	return i == len(s)
}

// convertToNumerals is ConvertToNumerals: every Unicode decimal digit becomes its ASCII
// value. Upstream also converts other numeric characters (char.GetNumericValue); after
// NFKC those are either ASCII already or not integers, so they are left as they are.
func convertToNumerals(input string) string {
	var b strings.Builder
	for _, r := range input {
		if r > unicode.MaxASCII && unicode.IsDigit(r) {
			b.WriteByte(byte('0' + digitValue(r)))
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// digitValue returns the value of a Unicode decimal digit: Nd characters come in runs
// of ten starting at zero.
func digitValue(r rune) int {
	start := r
	for unicode.IsDigit(start - 1) {
		start--
	}
	return int(r-start) % 10
}
