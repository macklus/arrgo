// Ported from Radarr (GPL-3.0): src/NzbDrone.Core/Parser/Parser.cs (ParseImdbId,
// ParseTmdbId, ParseEdition, ReplaceGermanUmlauts, NormalizeImdbId, ToUrlSlug,
// CleanMovieTitle, NormalizeMovieTitle, NormalizeTitle, SimplifyReleaseTitle,
// ParseHardcodeSubs, HasMultipleLanguages), src/NzbDrone.Core/MediaFiles/FileExtensions.cs,
// src/NzbDrone.Core/MediaFiles/MediaFileExtensions.cs and
// src/NzbDrone.Common/Extensions/StringExtensions.cs (RemoveAccent),
// commit 9deb1d9d5e6db63a3e072b16a21a49554516e47e.

package movie

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/dlclark/regexp2"
	"golang.org/x/text/unicode/norm"

	"github.com/macklus/arrgo/internal/media/parse/arr"
)

// mediaExtensions are the keys of MediaFileExtensions.FileExtensions.
var mediaExtensions = map[string]bool{
	".webm": true,
	".m4v":  true, ".3gp": true, ".nsv": true, ".ty": true, ".strm": true, ".rm": true,
	".rmvb": true, ".m3u": true, ".ifo": true, ".mov": true, ".qt": true, ".divx": true,
	".xvid": true, ".bivx": true, ".nrg": true, ".pva": true, ".wmv": true, ".asf": true,
	".asx": true, ".ogm": true, ".ogv": true, ".m2v": true, ".avi": true, ".bin": true,
	".dat": true, ".dvr-ms": true, ".mpg": true, ".mpeg": true, ".mp4": true, ".avc": true,
	".vp3": true, ".svq3": true, ".nuv": true, ".viv": true, ".dv": true, ".fli": true,
	".flv": true, ".wpl": true,
	".img": true, ".iso": true, ".vob": true,
	".mkv": true, ".mk3d": true, ".ts": true, ".wtv": true,
	".m2ts": true,
}

// usenetExtensions is FileExtensions.UsenetExtensions.
var usenetExtensions = map[string]bool{".par2": true, ".nzb": true}

// RemoveFileExtension strips a trailing media or usenet extension
// (FileExtensions.RemoveFileExtension).
func RemoveFileExtension(title string) string {
	return arr.ReplaceFunc(fileExtensionRegex, title, func(m regexp2.Match) string {
		ext := strings.ToLower(m.String())
		if mediaExtensions[ext] || usenetExtensions[ext] {
			return ""
		}
		return m.String()
	})
}

// ParseImdbID returns the first "tt" + 7 or 8 digits id, or "".
func ParseImdbID(title string) string {
	m := arr.Match(reportImdbID, title)
	if m == nil {
		return ""
	}
	v := arr.Val(arr.Group(m, "imdbid"))
	if n := len(v); n == 9 || n == 10 {
		return v
	}
	return ""
}

// ParseTmdbID returns the id of a "tmdb-123" / "tmdbid-123" tag, or 0.
func ParseTmdbID(title string) int {
	m := arr.Match(reportTmdbID, title)
	if m == nil {
		return 0
	}
	v, ok := parseCSInt(arr.Val(arr.Group(m, "tmdbid")), 32)
	if !ok {
		return 0
	}
	return int(v)
}

// ParseEdition returns the edition found in a title ("Director's Cut"), dots as
// spaces, or "".
func ParseEdition(languageTitle string) string {
	m := arr.Match(reportEditionRegex, languageTitle)
	if m == nil {
		return ""
	}
	v := arr.Val(arr.Group(m, "edition"))
	if strings.TrimSpace(v) == "" {
		return ""
	}
	return strings.ReplaceAll(v, ".", " ")
}

// ReplaceGermanUmlauts transliterates ä ö ü Ä Ö Ü ß.
func ReplaceGermanUmlauts(s string) string {
	return strings.NewReplacer(
		"ä", "ae", "ö", "oe", "ü", "ue",
		"Ä", "Ae", "Ö", "Oe", "Ü", "Ue",
		"ß", "ss",
	).Replace(s)
}

// NormalizeImdbID turns "123", "tt123" into "tt0000123"; "" when invalid (C# null).
func NormalizeImdbID(imdbID string) string {
	if strings.TrimSpace(imdbID) == "" {
		return ""
	}
	if !arr.IsMatch(imdbRegex, imdbID) {
		return ""
	}
	if len(imdbID) > 2 {
		digits := strings.ReplaceAll(imdbID, "tt", "")
		if len(digits) < 7 {
			digits = strings.Repeat("0", 7-len(digits)) + digits
		}
		return "tt" + digits
	}
	return ""
}

// TryNormalizeImdbID is NormalizeImdbID with a success flag.
func TryNormalizeImdbID(value string) (string, bool) {
	r := NormalizeImdbID(value)
	return r, r != ""
}

// URLSlug is ToURLSlug with the upstream defaults.
func URLSlug(value string) string {
	return ToURLSlug(value, false, "-_", "-_")
}

// ToURLSlug lowercases, strips accents, turns spaces into dashes, removes (or
// dashes) invalid characters, trims trimEndChars from both ends and collapses runs of
// deduplicateChars. Empty trimEndChars/deduplicateChars (C# null or "") skip the step.
func ToURLSlug(value string, invalidDashReplacement bool, trimEndChars, deduplicateChars string) string {
	value = strings.ToLower(value)
	value = RemoveAccent(value)
	value = arr.Replace(slugSpaceRegex, value, "-")

	repl := ""
	if invalidDashReplacement {
		repl = "-"
	}
	value = arr.Replace(slugInvalidRegex, value, repl)

	if trimEndChars != "" {
		value = strings.Trim(value, trimEndChars)
	}

	if deduplicateChars != "" {
		// Built from the caller's characters as upstream does, without escaping.
		re := arr.Re(`([`+deduplicateChars+`]){2,}`, false)
		value = arr.Replace(re, value, "$1")
	}
	return value
}

// CleanMovieTitle is the normalised form used to compare titles: articles and
// conjunctions in the middle removed, punctuation removed, lower case, umlauts
// transliterated, accents removed. All-digit titles are returned as they are.
func CleanMovieTitle(title string) string {
	if strings.TrimSpace(title) == "" {
		return title
	}

	// If the title only contains numbers return it as is (C# long.TryParse).
	if _, ok := parseCSInt(title, 64); ok {
		return title
	}

	return RemoveAccent(ReplaceGermanUmlauts(strings.ToLower(arr.Replace(normalizeRegex, title, ""))))
}

// NormalizeMovieTitle drops part/special/edition/christmas words and punctuation.
func NormalizeMovieTitle(title string) string {
	title = arr.Replace(specialEpisodeWordRegex, title, "")
	title = arr.Replace(punctuationRegex, title, " ")
	title = arr.Replace(duplicateSpacesRegex, title, " ")
	return strings.ToLower(strings.TrimSpace(title))
}

// NormalizeTitle drops punctuation and a leading article.
func NormalizeTitle(title string) string {
	title = arr.Replace(punctuationRegex, title, "")
	title = arr.Replace(articleWordRegex, title, "")
	title = arr.Replace(duplicateSpacesRegex, title, " ")
	title = arr.Replace(specialCharRegex, title, "")
	return strings.ToLower(strings.TrimSpace(title))
}

// SimplifyReleaseTitle removes < > ? * | and the spaces before them.
func SimplifyReleaseTitle(title string) string {
	return arr.Replace(simpleReleaseTitleRegex, title, "")
}

// ParseHardcodeSubs returns the hardcoded-subs tag ("KORSUB"), "Generic Hardcoded
// Subs" for HC/SUBBED, or "" (C# null). The last match wins.
func ParseHardcodeSubs(title string) string {
	ms := arr.Matches(hardcodedSubsRegex, title)
	if len(ms) == 0 {
		return ""
	}
	m := ms[len(ms)-1]
	if g := arr.Group(m, "hcsub"); arr.Ok(g) {
		return arr.Val(g)
	}
	if arr.Ok(arr.Group(m, "hc")) {
		return "Generic Hardcoded Subs"
	}
	return ""
}

// HasMultipleLanguages reports a "multi" token.
func HasMultipleLanguages(title string) bool {
	return arr.IsMatch(multiRegex, title)
}

// RemoveAccent decomposes (NFD), drops non-spacing marks and recomposes (NFC).
func RemoveAccent(text string) string {
	d := norm.NFD.String(text)
	var b strings.Builder
	for _, r := range d {
		if !unicode.Is(unicode.Mn, r) {
			b.WriteRune(r)
		}
	}
	return norm.NFC.String(b.String())
}

// csIntRe is the shape accepted by C# int.TryParse / long.TryParse with the default
// NumberStyles.Integer: surrounding white space and a leading sign.
var csIntRe = regexp.MustCompile(`^[ \t\n\v\f\r]*([+-]?[0-9]+)[ \t\n\v\f\r]*$`)

// parseCSInt is C# int.TryParse (bits 32) / long.TryParse (bits 64).
func parseCSInt(s string, bits int) (int64, bool) {
	m := csIntRe.FindStringSubmatch(s)
	if m == nil {
		return 0, false
	}
	v, err := strconv.ParseInt(m[1], 10, bits)
	if err != nil {
		return 0, false
	}
	return v, true
}

func isInt32(s string) bool {
	_, ok := parseCSInt(s, 32)
	return ok
}
