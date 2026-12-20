// Ported from Radarr (GPL-3.0): src/NzbDrone.Core/Parser/Parser.cs (ParseMoviePath,
// ParseMovieTitle, ParseMovieMatchCollection, ValidateBeforeParsing, GetSubGroup,
// GetReleaseHash) and src/NzbDrone.Core/Parser/Model/ParsedMovieInfo.cs,
// commit 9deb1d9d5e6db63a3e072b16a21a49554516e47e.

// Package movie is a port of Radarr's movie release-name parser: title(s), year,
// edition, IMDb/TMDb ids, release hash, hardcoded subs. Quality, languages and the
// release group live in sibling packages and are reached through the hooks below.
package movie

import (
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"unicode"

	"github.com/dlclark/regexp2"

	"github.com/macklus/arrgo/internal/media/parse/arr"
)

// Hooks into the parsers that live in other packages. arrgo wires them at startup;
// the defaults behave as if nothing were recognised.
var (
	// QualityKnown reports whether QualityParser.ParseQualityName(name).Quality is
	// not Unknown. It decides whether a trailing "[...]" block is a quality tag that
	// is stripped before matching the title (CleanQualityBrackets).
	QualityKnown = func(name string) bool { return false }

	// ParseReleaseGroup is ReleaseGroupParser.ParseReleaseGroup, called with the
	// simple release title (title replaced by "A Movie"). "" means none (C# null).
	ParseReleaseGroup = func(title string) string { return "" }
)

// MovieInfo is ParsedMovieInfo without the fields owned by other packages. Strings
// that are null upstream are "" here.
type MovieInfo struct {
	MovieTitles        []string // primary title first, then the AKA alternatives
	OriginalTitle      string   // the input, untouched
	ReleaseTitle       string   // input without the media extension and trailing -/_
	SimpleReleaseTitle string   // ReleaseTitle with the title replaced by "A Movie"
	ReleaseGroup       string   // from ParseReleaseGroup, overridden by an anime [subgroup]
	ReleaseHash        string   // anime CRC, e.g. "BF42B1C8"
	Edition            string
	Year               int
	ImdbID             string
	TmdbID             int
	HardcodedSubs      string // "" when none (C# null)

	// LanguageTitle is the string Radarr hands to LanguageParser.ParseLanguages
	// (SimpleReleaseTitle with the release group replaced by "RlsGrp").
	LanguageTitle string
	// QualityTitle is the string Radarr hands to QualityParser.ParseQuality.
	QualityTitle string

	// Pattern is the Name of the pattern (TitlePatterns or FolderPatterns) that matched.
	Pattern string
}

// PrimaryMovieTitle is the first title, or "" when there is none.
func (m *MovieInfo) PrimaryMovieTitle() string {
	if len(m.MovieTitles) > 0 {
		return m.MovieTitles[0]
	}
	return ""
}

// String mirrors ParsedMovieInfo.ToString without the quality.
func (m *MovieInfo) String() string {
	return fmt.Sprintf("%s - %d", m.PrimaryMovieTitle(), m.Year)
}

type namedRe struct {
	name string
	re   *regexp2.Regexp
}

// Parser runs a set of title patterns (and folder patterns for directories).
type Parser struct {
	titles  []namedRe
	folders []namedRe
}

// New builds a parser from title patterns (usually TitlePatterns(), possibly with
// some disabled) and the default FolderPatterns(). Patterns that do not compile are
// reported and skipped.
func New(patterns []arr.Pattern) (*Parser, []error) {
	return NewWithFolders(patterns, FolderPatterns())
}

// NewWithFolders is New with explicit folder patterns.
func NewWithFolders(titles, folders []arr.Pattern) (*Parser, []error) {
	var errs []error
	compile := func(ps []arr.Pattern) []namedRe {
		var out []namedRe
		for _, p := range ps {
			re, err := p.Compile()
			if err != nil {
				errs = append(errs, fmt.Errorf("pattern %q: %w", p.Name, err))
				continue
			}
			out = append(out, namedRe{p.Name, re})
		}
		return out
	}
	p := &Parser{titles: compile(titles), folders: compile(folders)}
	return p, errs
}

var (
	defaultOnce   sync.Once
	defaultParser *Parser
)

// Default is the parser with every upstream pattern.
func Default() *Parser {
	defaultOnce.Do(func() {
		p, errs := New(TitlePatterns())
		if len(errs) > 0 {
			panic(errs[0])
		}
		defaultParser = p
	})
	return defaultParser
}

// ParseMoviePath parses a file path: the file name (as a folder name), then
// "directory file", then the directory name with the file's extension.
func (p *Parser) ParseMoviePath(path string) (*MovieInfo, bool) {
	name := filepath.Base(path)
	dir := filepath.Base(filepath.Dir(path))
	ext := filepath.Ext(name)

	if r, ok := p.ParseMovieTitle(name, true); ok {
		return r, true
	}
	if r, ok := p.ParseMovieTitle(dir+" "+name, false); ok {
		return r, true
	}
	return p.ParseMovieTitle(dir+ext, false)
}

// ParseMovieTitle parses a release name. isDir adds the folder patterns.
func (p *Parser) ParseMovieTitle(title string, isDir bool) (result *MovieInfo, ok bool) {
	// Upstream wraps the whole parse in a catch-all that returns null.
	defer func() {
		if recover() != nil {
			result, ok = nil, false
		}
	}()

	originalTitle := title

	if !validateBeforeParsing(title) {
		return nil, false
	}

	if arr.IsMatch(reversedTitleRegex, title) {
		// Upstream interpolates the reversed char[] directly
		// ($"{titleWithoutExtension}..."), which yields "System.Char[]"; we do what
		// the code intends (and what Sonarr does): reverse the name, keep the extension.
		withoutExt := RemoveFileExtension(title)
		r := []rune(withoutExt)
		for i, j := 0, len(r)-1; i < j; i, j = i+1, j-1 {
			r[i], r[j] = r[j], r[i]
		}
		title = string(r) + title[len(withoutExt):]
	}

	releaseTitle := RemoveFileExtension(title)

	// Trim dashes from end.
	releaseTitle = strings.Trim(releaseTitle, "-_")

	releaseTitle = strings.ReplaceAll(releaseTitle, "【", "[")
	releaseTitle = strings.ReplaceAll(releaseTitle, "】", "]")

	// ParserCommon.PreSubstitutionRegex is empty upstream.

	simpleTitle := arr.Replace(simpleTitleRegex, releaseTitle, "")

	// TODO upstream: quick fix stripping [url] - prefixes.
	simpleTitle = arr.Replace(websitePrefixRegex, simpleTitle, "")
	simpleTitle = arr.Replace(websitePostfixRegex, simpleTitle, "")

	simpleTitle = arr.Replace(cleanTorrentSuffixRegex, simpleTitle, "")

	simpleTitle = arr.ReplaceFunc(cleanQualityBracketsRegex, simpleTitle, func(m regexp2.Match) string {
		if QualityKnown(m.String()) {
			return ""
		}
		return m.String()
	})

	all := p.titles
	if isDir {
		all = append(append([]namedRe(nil), p.titles...), p.folders...)
	}

	for _, nr := range all {
		match := arr.Match(nr.re, simpleTitle)
		if match == nil {
			continue
		}

		result := parseMovieMatch(match)
		if result == nil {
			continue
		}
		result.Pattern = nr.name

		simpleReleaseTitle := arr.Replace(simpleReleaseTitleRegex, releaseTitle, "")

		titleGroup := arr.Group(match, "title")
		replaceString := result.PrimaryMovieTitle()
		if arr.Ok(titleGroup) {
			replaceString = arr.Val(titleGroup)
		}

		if strings.TrimSpace(replaceString) != "" {
			placeholder := "A Movie"
			if strings.Contains(replaceString, ".") {
				placeholder = "A.Movie"
			}
			if arr.Ok(titleGroup) {
				// The group position comes from simpleTitle but is applied to
				// simpleReleaseTitle, as upstream does. regexp2 indexes are in runes;
				// .NET's are UTF-16 units (equal outside the astral planes). An out of
				// range index throws upstream and ends the parse with null.
				c := titleGroup.Captures[len(titleGroup.Captures)-1]
				rs := []rune(simpleReleaseTitle)
				if c.Index+c.Length > len(rs) {
					return nil, false
				}
				simpleReleaseTitle = string(rs[:c.Index]) + placeholder + string(rs[c.Index+c.Length:])
			} else {
				simpleReleaseTitle = strings.ReplaceAll(simpleReleaseTitle, replaceString, placeholder)
			}
		}

		result.ReleaseGroup = ParseReleaseGroup(simpleReleaseTitle)

		if sub := getSubGroup(match); strings.TrimSpace(sub) != "" {
			result.ReleaseGroup = sub
		}

		result.HardcodedSubs = ParseHardcodeSubs(title)

		if strings.TrimSpace(result.ReleaseGroup) != "" {
			result.LanguageTitle = strings.ReplaceAll(simpleReleaseTitle, result.ReleaseGroup, "RlsGrp")
		} else {
			result.LanguageTitle = simpleReleaseTitle
		}

		result.QualityTitle = title

		if strings.TrimSpace(result.Edition) == "" {
			result.Edition = ParseEdition(simpleReleaseTitle)
		}

		result.ReleaseHash = getReleaseHash(match)

		result.OriginalTitle = originalTitle
		result.ReleaseTitle = releaseTitle
		result.SimpleReleaseTitle = simpleReleaseTitle

		result.ImdbID = ParseImdbID(simpleReleaseTitle)
		result.TmdbID = ParseTmdbID(simpleReleaseTitle)

		return result, true
	}

	return nil, false
}

func parseMovieMatch(match *regexp2.Match) *MovieInfo {
	titleGroup := arr.Group(match, "title")
	if !arr.Ok(titleGroup) || arr.Val(titleGroup) == "(" {
		return nil
	}

	movieName := strings.ReplaceAll(arr.Val(titleGroup), "_", " ")
	movieName = arr.Replace(normalizeAlternativeTitleRegex, movieName, " AKA ")
	movieName = strings.Trim(arr.Replace(requestInfoRegex, movieName, ""), " ")

	parts := strings.Split(movieName, ".")
	var b strings.Builder
	previousAcronym := false
	for n, part := range parts {
		nextPart := ""
		if len(parts) >= n+2 {
			nextPart = parts[n+1]
		}
		lower := strings.ToLower(part)
		partLen := utf16Len(part)

		switch {
		case partLen == 1 && lower != "a" && !isInt32(part) &&
			(previousAcronym || n < len(parts)-1) &&
			(previousAcronym || utf16Len(nextPart) != 1 || !isInt32(nextPart)):
			b.WriteString(part + ".")
			previousAcronym = true
		case lower == "a" && (previousAcronym || utf16Len(nextPart) == 1):
			b.WriteString(part + ".")
			previousAcronym = true
		case lower == "dr":
			b.WriteString(part + ".")
			previousAcronym = true
		default:
			if previousAcronym {
				b.WriteString(" ")
				previousAcronym = false
			}
			b.WriteString(part + " ")
		}
	}
	movieName = strings.Trim(b.String(), " ")

	year, _ := parseCSInt(arr.Val(arr.Group(match, "year")), 32)

	result := &MovieInfo{Year: int(year)}

	if g := arr.Group(match, "edition"); arr.Ok(g) {
		result.Edition = strings.ReplaceAll(arr.Val(g), ".", " ")
	}

	titles := []string{movieName}

	// Delete parentheses of the form (aka ...).
	unbracketed := arr.Replace(bracketedAlternativeTitleRegex, movieName, "$1 AKA $2")

	// Split by AKA and filter out empty and duplicate names.
	for _, alt := range regexSplit(alternativeTitleRegex, unbracketed) {
		if strings.TrimSpace(alt) != "" && alt != movieName {
			titles = append(titles, alt)
		}
	}
	result.MovieTitles = titles

	return result
}

func validateBeforeParsing(title string) bool {
	lower := strings.ToLower(title)
	if strings.Contains(lower, "password") && strings.Contains(lower, "yenc") {
		return false
	}

	// C# char.IsLetterOrDigit.
	if strings.IndexFunc(title, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) < 0 {
		return false
	}

	withoutExt := RemoveFileExtension(title)
	for _, re := range rejectHashedReleasesRegex {
		if arr.IsMatch(re, withoutExt) {
			return false
		}
	}
	return true
}

func getSubGroup(match *regexp2.Match) string {
	return arr.Val(arr.Group(match, "subgroup"))
}

func getReleaseHash(match *regexp2.Match) string {
	g := arr.Group(match, "hash")
	if !arr.Ok(g) {
		return ""
	}
	v := strings.Trim(arr.Val(g), "[]")
	if v == "1280x720" {
		return ""
	}
	return v
}

// regexSplit is C# Regex.Split for a pattern without capturing groups. regexp2
// match indexes are rune offsets.
func regexSplit(re *regexp2.Regexp, s string) []string {
	rs := []rune(s)
	var out []string
	last := 0
	for _, m := range arr.Matches(re, s) {
		out = append(out, string(rs[last:m.Index]))
		last = m.Index + m.Length
	}
	return append(out, string(rs[last:]))
}

func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		if r >= 0x10000 {
			n += 2
		} else {
			n++
		}
	}
	return n
}
