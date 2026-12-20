// Ported from Sonarr and Radarr (GPL-3.0) to Go for arrgo: the minimum of
// ParserCommon, RegexReplace and FileExtensions that ReleaseGroupParser needs.
//
//	Sonarr src/NzbDrone.Core/Parser/ParserCommon.cs, Parser/RegexReplace.cs,
//	       MediaFiles/FileExtensions.cs, MediaFiles/MediaFileExtensions.cs
//	       (commit a9236f8c8240f11fdc55a66b359a277e34677c4e)
//	Radarr src/NzbDrone.Core/Parser/ParserCommon.cs, Parser/RegexReplace.cs,
//	       MediaFiles/FileExtensions.cs, MediaFiles/MediaFileExtensions.cs
//	       (commit 9deb1d9d5e6db63a3e072b16a21a49554516e47e)
//
// Copyright (c) Team Sonarr / Team Radarr; ported to Go for arrgo.

package group

import (
	"strings"

	"github.com/dlclark/regexp2"

	"github.com/macklus/arrgo/internal/media/parse/arr"
)

// regexReplace is upstream RegexReplace with a replacement string.
type regexReplace struct {
	re   *regexp2.Regexp
	repl string
}

func newRegexReplace(expr, repl string, ignoreCase bool) regexReplace {
	return regexReplace{arr.Re(expr, ignoreCase), repl}
}

// Replace is RegexReplace.Replace.
func (r regexReplace) Replace(s string) string { return arr.Replace(r.re, s, r.repl) }

// TryReplace is RegexReplace.TryReplace: it always replaces and reports whether the
// pattern matched before.
func (r regexReplace) TryReplace(s *string) bool {
	ok := arr.IsMatch(r.re, *s)
	*s = arr.Replace(r.re, *s, r.repl)
	return ok
}

// preSubstitutionTV is Sonarr's ParserCommon.PreSubstitutionRegex (Radarr's is empty).
var preSubstitutionTV = func() []regexReplace {
	src := []struct {
		expr, repl string
		ignoreCase bool
	}{
		// Korean series without season number, replace with S01Exxx and remove airdate
		{`\.E(\d{2,4})\.\d{6}\.(.*-(F1RST|NEXT))$`, ".S01E$1.$2", false},
		// Some Chinese anime releases contain both English and Chinese titles, remove the Chinese title and replace with normal anime pattern
		{`^\[(?:(?<subgroup>[^\]]+?)(?:[\u4E00-\u9FCC]+)?)\]\[(?<title>[^\]]+?)(?:\s(?<chinesetitle>[\u4E00-\u9FCC][^\]]*?))\]\[(?:(?:[\u4E00-\u9FCC]+?)?(?<episode>\d{1,4})(?:[\u4E00-\u9FCC]+?)?)\]`, "[${subgroup}] ${title} - ${episode} - ", false},
		// Chinese LoliHouse/ZERO/Lilith-Raws/Skymoon-Raws/orion origin releases don't use the expected brackets, normalize using brackets
		{`^\[(?<subgroup>[^\]]*?(?:LoliHouse|ZERO|Lilith-Raws|Skymoon-Raws|orion origin)[^\]]*?)\](?<title>[^\[\]]+?)(?: - (?<episode>[0-9-]+)\s*|\[第?(?<episode>[0-9]+(?:-[0-9]+)?)话?(?:END|完)?\])\[`, "[${subgroup}][${title}][${episode}][", false},
		// Most Chinese anime releases contain additional brackets/separators for chinese and non-chinese titles, remove junk first and if it has S0x as season number, convert it to Sx
		{`^\[(?<subgroup>[^\]]+)\](?:\s?★[^\[ -]+\s?)?\[?(?:(?<chinesetitle>(?=[^\]]*?[\u4E00-\u9FCC])[^\]]*?)(?:\]\[|\s*[_/·]\s*)){0,2}(?<title>[^\[\]]+?)(?:\s(?:S?(?<!\d+)((0)(?<season>\d)|(?<season>[1-9]\d))(?!\d+)))\]?(?:\[\d{4}\])?\[第?(?<episode>[0-9]+(?:-[0-9]+)?)(?:话|集)?(?: ?END|完| ?Fin)?\]`, "[${subgroup}] ${title} S${season} - ${episode} ", false},
		// Some Chinese releases don't include a separation between Chinese and English titles within the same bracketed group
		{`^\[(?<subgroup>[^\]]+)\]\[(?<chinesetitle>(?<![^a-zA-Z0-9])[^a-zA-Z0-9]+)(?<title>[^\]]+?)\](?:\[\d{4}\])?\[第?(?<episode>[0-9]+(?:-[0-9]+)?)(?:话|集)?(?: ?END|完| ?Fin)?\]`, "[${subgroup}] ${title} - ${episode} ", false},
		// Chinese season packs, that may not actually have the full season so treated as multi-episode
		{`^\[(?<subgroup>[^\]]+)\](?:\s?★[^\[ -]+\s?)?\[?(?:(?<chinesetitle>(?=[^\]]*?[\u4E00-\u9FCC])[^\]]*?)(?:\]\[|\s*[_/·]\s*)){0,2}(?<title>[^\]]+?)\]?(?:\[\d{4}\])?\[(?:第|全)?(?<episode>[0-9]{1,4}-[0-9]{1,4})(?:话|集)?\](?:\[(?<language>.+?)\+.+?\])[_. ](?<title>.+?)S(?<season>[0-9]{1,2})(?<rest>.+?)$`, "${title}S${season}E${episode}.${language}${rest}", false},
		// Chinese season packs, that actually have the full season so treated as multi-episode
		{`^\[(?<subgroup>[^\]]+)\](?:\s?★[^\[ -]+\s?)?\[?(?:(?<chinesetitle>(?=[^\]]*?[\u4E00-\u9FCC])[^\]]*?)(?:\]\[|\s*[_/·]\s*)){0,2}(?<title>[^\]]+?)\]?(?:\[\d{4}\])?\[(?:全)?(?<episode>[0-9]{1,4})(?:话|集)?\](?:\[(?<language>.+?)\+.+?\])[_. ](?<title>.+?)S(?<season>[0-9]{1,2})(?<rest>.+?)$`, "${title}S${season}.${language}${rest}", false},
		// Most Chinese anime releases contain additional brackets/separators for chinese and non-chinese titles, remove junk and replace with normal anime pattern
		{`^\[(?<subgroup>[^\]]+)\](?:\s?★[^\[ -]+\s?)?\[?(?:(?<chinesetitle>(?=[^\]]*?[\u4E00-\u9FCC])[^\]]*?)(?:\]\[|\s*[_/·]\s*)){0,2}(?<title>[^\]]+?)\]?(?:\[\d{4}\])?\[第?(?<episode>[0-9]{1,4}(?:-[0-9]{1,4})?)(?:话|集)?(?: ?END|完| ?Fin)?\]`, "[${subgroup}] ${title} - ${episode} ", false},
		// Some Chinese anime releases contain both Chinese and English titles, remove the Chinese title first and if it has S0x as season number, convert it to Sx
		{`^\[(?<subgroup>[^\]]+)\](?:\s)(?:(?<chinesetitle>(?=[^\]]*?[\u4E00-\u9FCC])[^\]]*?)(?:\s/\s))(?<title>[^\[\]]+?)(?:\s(?:S?(?<!\d+)((0)(?<season>\d)|(?<season>[1-9]\d))(?!\d+)))(?:[- ]+)(?<episode>[0-9]+(?:-[0-9]+)?)话?(?:END|完)?`, "[${subgroup}] ${title} S${season} - ${episode} ", false},
		// Some Chinese anime releases contain both English and Chinese titles, remove the Chinese title and replace with normal anime pattern
		{`^\[(?<subgroup>[^\]]+)\](?:\s)(?:(?<title>[^\]]+?)(?:\s/\s))(?<chinesetitle>(?=[^\]]*?[\u4E00-\u9FCC])[^\]]*?)(?:[- ]+)(?<episode>[0-9]+(?:-[0-9]+)?(?![a-z]))话?(?:END|完)?`, "[${subgroup}] ${title} - ${episode} ", false},
		// Some Chinese anime releases contain both Chinese and English titles, remove the Chinese title and replace with normal anime pattern
		{`^\[(?<subgroup>[^\]]+)\](?:\s)(?:(?<chinesetitle>(?=[^\]]*?[\u4E00-\u9FCC])[^\]]*?)(?:\s/\s))(?<title>[^\]]+?)(?:[- ]+)(?<episode>[0-9]+(?:-[0-9]+)?(?![a-z]))话?(?:END|完)?`, "[${subgroup}] ${title} - ${episode} ", false},
		// GM-Team releases with lots of square brackets
		{`^\[(?<subgroup>[^\]]+)\](?:(?<chinesubgroup>\[(?=[^\]]*?[\u4E00-\u9FCC])[^\]]*\])+)\[(?<title>[^\]]+?)\](?<junk>\[[^\]]+\])*\[(?<episode>[0-9]+(?:-[0-9]+)?)( END| Fin)?\]`, "[${subgroup}] ${title} - ${episode} ", false},
		// Some Chinese anime releases contain both Chinese and English titles separated by | instead of /, remove the Chinese title and replace with normal anime pattern
		{`^\[(?<subgroup>[^\]]+)\](?:\s)(?:(?<chinesetitle>(?=[^\]]*?[\u4E00-\u9FCC])[^\]]*?)(?:\s\|\s))(?<title>[^\]]+?)(?:[- ]+)(?<episode>[0-9]+(?:-[0-9]+)?(?![a-z]))话?(?:END|完)?`, "[${subgroup}] ${title} - ${episode} ", false},
		// Spanish releases with information in brackets
		{`^(?<title>.+?(?=[ ._-]\()).+?\((?<year>\d{4})\/(?<info>S[^\/]+)`, "${title} (${year}) - ${info} ", false},
	}
	out := make([]regexReplace, len(src))
	for i, p := range src {
		out[i] = newRegexReplace(p.expr, p.repl, p.ignoreCase)
	}
	return out
}()

// Identical in Sonarr and Radarr.
var (
	websitePrefixRegex = newRegexReplace(`^(?:(?:\[|\()\s*)?(?:www\.)?[-a-z0-9-]{1,256}\.(?<!Naruto-Kun\.)(?:[a-z]{2,6}\.[a-z]{2,6}|xn--[a-z0-9-]{4,}|[a-z]{2,})\b(?:\s*(?:\]|\))|[ -]{2,})[ -]*`, "", true)

	cleanTorrentSuffixRegex = newRegexReplace(`\[(?:ettv|rartv|rarbg|cttv|publichd)\]$`, "", true)

	fileExtensionRegex = arr.Re(`\.[a-z0-9]{2,4}$`, true)
)

// usenetExtensions is FileExtensions.UsenetExtensions.
var usenetExtensions = map[string]bool{".par2": true, ".nzb": true}

// mediaExtensionsTV / mediaExtensionsMovie are the keys of MediaFileExtensions
// (Radarr adds .mk3d).
var mediaExtensionsTV = map[string]bool{}

var mediaExtensionsMovie = map[string]bool{".mk3d": true}

func init() {
	for _, e := range strings.Fields(".webm .m4v .3gp .nsv .ty .strm .rm .rmvb .m3u .ifo .mov .qt .divx .xvid .bivx .nrg .pva .wmv .asf .asx .ogm .ogv .m2v .avi .bin .dat .mpg .mpeg .mp4 .avc .vp3 .svq3 .nuv .viv .dv .fli .flv .wpl .img .iso .vob .mkv .ts .wtv .m2ts") {
		mediaExtensionsTV[e] = true
		mediaExtensionsMovie[e] = true
	}
}

// removeFileExtension is FileExtensions.RemoveFileExtension: drops a trailing media or
// usenet extension, keeps any other.
func removeFileExtension(title string, movie bool) string {
	media := mediaExtensionsTV
	if movie {
		media = mediaExtensionsMovie
	}
	return arr.ReplaceFunc(fileExtensionRegex, title, func(m regexp2.Match) string {
		ext := strings.ToLower(m.String())
		if media[ext] || usenetExtensions[ext] {
			return ""
		}
		return m.String()
	})
}

// trimSpace is C# string.Trim().
func trimSpace(s string) string { return strings.TrimSpace(s) }
