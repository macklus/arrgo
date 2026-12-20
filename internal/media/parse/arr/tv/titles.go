// Ported from Sonarr (GPL-3.0): src/NzbDrone.Core/Parser/Parser.cs (CleanSeriesTitle,
// NormalizeEpisodeTitle, NormalizeTitle, ParseSeasonTitle, SimplifyTitle) and
// src/NzbDrone.Common/Extensions/StringExtensions.cs (RemoveDiacritics), commit
// a9236f8c8240f11fdc55a66b359a277e34677c4e.

package tv

import (
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"github.com/macklus/arrgo/internal/media/parse/arr"
)

// CleanSeriesTitle is Parser.CleanSeriesTitle: the normalised form Sonarr uses to
// compare series titles ("The Series (2009)" -> "theseries2009").
func CleanSeriesTitle(title string) string {
	if strings.TrimSpace(title) == "" {
		return title
	}

	// If Title only contains numbers return it as is.
	if isInt64(title) {
		return title
	}

	// Replace `%` with `percent` to deal with the 3% case
	title = arr.Replace(percentRegex, title, "percent")

	return removeDiacritics(strings.ToLower(normalizeRegex.Replace(title)))
}

// isInt64 is long.TryParse (NumberStyles.Integer).
func isInt64(s string) bool {
	s = strings.Trim(s, " \t\n\v\f\r")
	if s == "" {
		return false
	}
	for i, r := range s {
		if (r == '-' || r == '+') && i == 0 {
			continue
		}
		if r < '0' || r > '9' {
			return false
		}
	}
	_, err := strconv.ParseInt(s, 10, 64)
	return err == nil
}

// removeDiacritics stands for Diacritical.Net's RemoveDiacritics: combining marks are
// dropped after canonical decomposition, and the letters that do not decompose are
// mapped by hand (Diacritical.Net uses a lookup table with the same intent).
func removeDiacritics(s string) string {
	var b strings.Builder
	for _, r := range norm.NFD.String(s) {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		if rep, ok := diacriticFallback[r]; ok {
			b.WriteString(rep)
			continue
		}
		b.WriteRune(r)
	}
	return norm.NFC.String(b.String())
}

var diacriticFallback = map[rune]string{
	'ð': "d", 'Ð': "D", 'đ': "d", 'Đ': "D", 'ø': "o", 'Ø': "O", 'ł': "l", 'Ł': "L",
	'ħ': "h", 'Ħ': "H", 'ı': "i", 'ŧ': "t", 'Ŧ': "T", 'ß': "ss", 'æ': "ae", 'Æ': "AE",
	'œ': "oe", 'Œ': "OE", 'þ': "th", 'Þ': "TH",
}

// NormalizeEpisodeTitle is Parser.NormalizeEpisodeTitle.
func NormalizeEpisodeTitle(title string) string {
	for _, re := range specialEpisodeTitleRegex {
		if m := arr.Match(re, title); m != nil {
			title = arr.Val(arr.Group(m, "episodetitle"))
			break
		}
	}

	title = arr.Replace(partRegex, title, "")
	title = arr.Replace(punctuationRegex, title, " ")
	title = arr.Replace(duplicateSpacesRegex, title, " ")

	return strings.ToLower(strings.TrimSpace(title))
}

// NormalizeTitle is Parser.NormalizeTitle.
func NormalizeTitle(title string) string {
	title = arr.Replace(punctuationRegex, title, "")
	title = arr.Replace(articleWordRegex, title, "")
	title = arr.Replace(duplicateSpacesRegex, title, " ")

	return strings.ToLower(strings.TrimSpace(title))
}

// SimplifyTitle is Parser.SimplifyTitle.
func SimplifyTitle(title string) string {
	if !validateBeforeParsing(title) {
		return title
	}
	if arr.IsMatch(reversedTitleRegex, title) {
		title = reverseTitle(title)
	}
	title = websitePrefixRegex.Replace(title)
	title = websitePostfixRegex.Replace(title)
	return cleanTorrentSuffixRegex.Replace(title)
}

// ParseSeasonTitle is Parser.ParseSeasonTitle: anime season packs named only after the
// season's own title. Quality, languages and release group are left to other packages.
func ParseSeasonTitle(title string) (*EpisodeInfo, bool) {
	releaseTitle := RemoveFileExtension(title)

	if arr.IsMatch(animeSpecialMarkerRegex, releaseTitle) {
		return nil, false
	}

	// Anime season packs are commonly named after the season's own title with no season or
	// episode numbers. ParsingService will determine the correct series and season number
	// from scene mappings.
	seriesTitle := arr.Replace(animeSeasonReleaseMetadataRegex, releaseTitle, " ")
	seriesTitle = arr.Replace(duplicateSpacesRegex, seriesTitle, " ")
	seriesTitle = strings.TrimSpace(seriesTitle)

	// If any brackets remain we were unable to extract the season title correctly.
	if seriesTitle == "" || strings.ContainsAny(seriesTitle, "[](){}") {
		return nil, false
	}

	result := newEpisodeInfo()
	result.ReleaseTitle = releaseTitle
	result.SeriesTitle = seriesTitle
	result.SeriesTitleInfo = SeriesTitleInfo{Title: seriesTitle, TitleWithoutYear: seriesTitle}
	result.FullSeason = true
	result.IsSeasonTitle = true
	return result, true
}
