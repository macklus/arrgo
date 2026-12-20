// Ported from Sonarr (GPL-3.0): src/NzbDrone.Core/Parser/Parser.cs,
// src/NzbDrone.Core/Parser/ParserCommon.cs and src/NzbDrone.Core/MediaFiles/FileExtensions.cs,
// commit a9236f8c8240f11fdc55a66b359a277e34677c4e. Every expression is the C# verbatim
// string unchanged, with the same RegexOptions.IgnoreCase flag.

package tv

import (
	"github.com/dlclark/regexp2"

	"github.com/macklus/arrgo/internal/media/parse/arr"
)

// regexReplace is Sonarr's RegexReplace with a replacement string.
type regexReplace struct {
	re   *regexp2.Regexp
	repl string
}

func newRegexReplace(expr, repl string, ignoreCase bool) regexReplace {
	return regexReplace{re: arr.Re(expr, ignoreCase), repl: repl}
}

func (r regexReplace) Replace(s string) string { return arr.Replace(r.re, s, r.repl) }

// Parser.cs

var specialEpisodeTitleRegex = []*regexp2.Regexp{
	arr.Re(`\.S\d+E00\.(?<episodetitle>.+?)(?:\.(?:720p|1080p|2160p|HDTV|WEB|WEBRip|WEB-DL)\.|$)`, true),
	arr.Re(`\.S\d+\.Special\.(?<episodetitle>.+?)(?:\.(?:720p|1080p|2160p|HDTV|WEB|WEBRip|WEB-DL)\.|$)`, true),
}

var rejectHashedReleasesRegexes = []*regexp2.Regexp{
	// Generic match for md5 and mixed-case hashes.
	arr.Re(`^[0-9a-zA-Z]{32}`, false),
	// Generic match for shorter lower-case hashes.
	arr.Re(`^[a-z0-9]{24}$`, false),
	// Format seen on some NZBGeek releases
	// Be very strict with these coz they are very close to the valid 101 ep numbering.
	arr.Re(`^[A-Z]{11}\d{3}$`, false),
	arr.Re(`^[a-z]{12}\d{3}$`, false),
	// Backup filename (Unknown origins)
	arr.Re(`^Backup_\d{5,}S\d{2}-\d{2}$`, false),
	// 123 - Started appearing December 2014
	arr.Re(`^123$`, false),
	// abc - Started appearing January 2015
	arr.Re(`^abc$`, true),
	// abc - Started appearing 2020
	arr.Re(`^abc[-_. ]xyz`, true),
	// b00bs - Started appearing January 2015
	arr.Re(`^b00bs$`, true),
	// 170424_26 - Started appearing August 2018
	arr.Re(`^\d{6}_\d{2}$`, false),
	// additional Generic match for mixed-case hashes. - Started appearing Dec 2020
	arr.Re(`^[0-9a-zA-Z]{30}`, false),
	// additional Generic match for mixed-case hashes. - Started appearing Jan 2021
	arr.Re(`^[0-9a-zA-Z]{26}`, false),
	// additional Generic match for mixed-case hashes. - Started appearing Jan 2021
	arr.Re(`^[0-9a-zA-Z]{39}`, false),
	// additional Generic match for mixed-case hashes. - Started appearing Jan 2021
	arr.Re(`^[0-9a-zA-Z]{24}`, false),
}

var seasonFolderRegexes = []*regexp2.Regexp{
	arr.Re(`^(Season[ ._-]*\d+|Specials)$`, false),
}

var (
	// Regex to detect whether the title was reversed.
	reversedTitleRegex = arr.Re(`(?:^|[-._ ])(p027|p0801|\d{2,3}E-?\d{2}S)[-._ ]`, false)

	animeSeasonReleaseMetadataRegex = arr.Re(`\[[^\[\]]+\]|\([^()]+\)|\{[^{}]+\}`, false)
	animeSpecialMarkerRegex         = arr.Re(`\b(special|ova|ovd|ncop|nced)\b`, true)

	normalizeRegex = newRegexReplace(`((?:\b|_)(?<!^)([aà](?!$)|an|the|and|or|of)(?!$)(?:\b|_))|\W|_`, "", true)

	percentRegex = arr.Re(`(?<=\b\d+)%`, false)

	simpleTitleRegex = newRegexReplace(`(?:(480|540|576|720|1080|1440|2160)[ip]|(?<![a-z0-9])[248]k(?![a-z0-9])|[xh][\W_]?26[456]|DD\W?5\W1|[<>?*]|848x480|1280x720|1920x1080|3840x2160|4096x2160|(?<![a-f0-9])(8|10)[ -]?(b(?![a-z0-9])|bit))\s*?`, "", true)

	sixDigitAirDateRegex = arr.Re(`(?<=[_.-])(?<airdate>(?<!\d)(?<airyear>[1-9]\d{1})(?<airmonth>[0-1][0-9])(?<airday>[0-3][0-9]))(?=[_.-])`, true)

	cleanQualityBracketsRegex = arr.Re(`\[[a-z0-9 ._-]+\]$`, true)

	yearInTitleRegex = arr.Re(`^(?<title>.+?)[-_. ]+[\(\[]?(?<year>\d{4})(?!\d)[\]\)]?(?!.*[-_. ][\(\[]?\d{4}(?!\d))`, true)

	titleComponentsRegex = arr.Re(`^(?:(?<title>.+?) \((?<title>.+?)\)|(?<title>.+?) \| (?<title>.+?)|(?<title>.+?) AKA (?<title>.+?)|(?<title>.+?) / (?<title>.+?))$`, true)

	partRegex                = arr.Re(`\(\d+\)$`, false)
	punctuationRegex         = arr.Re(`[^\w\s]`, false)
	articleWordRegex         = arr.Re(`^(a|an|the)\s`, true)
	duplicateSpacesRegex     = arr.Re(`\s{2,}`, false)
	seasonFolderRegex        = arr.Re(`^(?:S|Season|Saison|Series|Stagione|Sezon)[-_. ]*(?<season>(?<!\d+)\d{1,4}(?!\d+))(?:[_. ]+(?!\d+)|$)`, true)
	simpleEpisodeNumberRegex = arr.Re(`^[ex]?(?<episode>(?<!\d+)\d{1,3}(?!\d+))(?:[ex-](?<episode>(?<!\d+)\d{1,3}(?!\d+)))?(?:[_. ](?!\d+)(?<remaining>.+)|$)`, true)

	requestInfoRegex = arr.Re(`^(?:\[.+?\])+`, false)

	multiRegex = arr.Re(`[-_. \[](?<multi>multi|multilang|multilanguage)[-_. \]]`, true)
)

var numbers = []string{"zero", "one", "two", "three", "four", "five", "six", "seven", "eight", "nine"}

var shortMonths = map[string]int{
	"jan": 1, "feb": 2, "mar": 3, "apr": 4, "may": 5, "jun": 6,
	"jul": 7, "aug": 8, "sep": 9, "oct": 10, "nov": 11, "dec": 12,
}

// ParserCommon.cs

var preSubstitutionRegex = []regexReplace{
	// Korean series without season number, replace with S01Exxx and remove airdate
	newRegexReplace(`\.E(\d{2,4})\.\d{6}\.(.*-(F1RST|NEXT))$`, ".S01E$1.$2", false),

	// Some Chinese anime releases contain both English and Chinese titles, remove the Chinese title and replace with normal anime pattern
	newRegexReplace(`^\[(?:(?<subgroup>[^\]]+?)(?:[一-鿌]+)?)\]\[(?<title>[^\]]+?)(?:\s(?<chinesetitle>[一-鿌][^\]]*?))\]\[(?:(?:[一-鿌]+?)?(?<episode>\d{1,4})(?:[一-鿌]+?)?)\]`, "[${subgroup}] ${title} - ${episode} - ", false),

	// Chinese LoliHouse/ZERO/Lilith-Raws/Skymoon-Raws/orion origin releases don't use the expected brackets, normalize using brackets
	newRegexReplace(`^\[(?<subgroup>[^\]]*?(?:LoliHouse|ZERO|Lilith-Raws|Skymoon-Raws|orion origin)[^\]]*?)\](?<title>[^\[\]]+?)(?: - (?<episode>[0-9-]+)\s*|\[第?(?<episode>[0-9]+(?:-[0-9]+)?)话?(?:END|完)?\])\[`, "[${subgroup}][${title}][${episode}][", false),

	// Most Chinese anime releases contain additional brackets/separators for chinese and non-chinese titles, remove junk first and if it has S0x as season number, convert it to Sx
	newRegexReplace(`^\[(?<subgroup>[^\]]+)\](?:\s?★[^\[ -]+\s?)?\[?(?:(?<chinesetitle>(?=[^\]]*?[一-鿌])[^\]]*?)(?:\]\[|\s*[_/·]\s*)){0,2}(?<title>[^\[\]]+?)(?:\s(?:S?(?<!\d+)((0)(?<season>\d)|(?<season>[1-9]\d))(?!\d+)))\]?(?:\[\d{4}\])?\[第?(?<episode>[0-9]+(?:-[0-9]+)?)(?:话|集)?(?: ?END|完| ?Fin)?\]`, "[${subgroup}] ${title} S${season} - ${episode} ", false),

	// Some Chinese releases don't include a separation between Chinese and English titles within the same bracketed group
	newRegexReplace(`^\[(?<subgroup>[^\]]+)\]\[(?<chinesetitle>(?<![^a-zA-Z0-9])[^a-zA-Z0-9]+)(?<title>[^\]]+?)\](?:\[\d{4}\])?\[第?(?<episode>[0-9]+(?:-[0-9]+)?)(?:话|集)?(?: ?END|完| ?Fin)?\]`, "[${subgroup}] ${title} - ${episode} ", false),

	// Chinese season packs, that may not actually have the full season so treated as multi-episode
	newRegexReplace(`^\[(?<subgroup>[^\]]+)\](?:\s?★[^\[ -]+\s?)?\[?(?:(?<chinesetitle>(?=[^\]]*?[一-鿌])[^\]]*?)(?:\]\[|\s*[_/·]\s*)){0,2}(?<title>[^\]]+?)\]?(?:\[\d{4}\])?\[(?:第|全)?(?<episode>[0-9]{1,4}-[0-9]{1,4})(?:话|集)?\](?:\[(?<language>.+?)\+.+?\])[_. ](?<title>.+?)S(?<season>[0-9]{1,2})(?<rest>.+?)$`, "${title}S${season}E${episode}.${language}${rest}", false),

	// Chinese season packs, that actually have the full season so treated as multi-episode
	newRegexReplace(`^\[(?<subgroup>[^\]]+)\](?:\s?★[^\[ -]+\s?)?\[?(?:(?<chinesetitle>(?=[^\]]*?[一-鿌])[^\]]*?)(?:\]\[|\s*[_/·]\s*)){0,2}(?<title>[^\]]+?)\]?(?:\[\d{4}\])?\[(?:全)?(?<episode>[0-9]{1,4})(?:话|集)?\](?:\[(?<language>.+?)\+.+?\])[_. ](?<title>.+?)S(?<season>[0-9]{1,2})(?<rest>.+?)$`, "${title}S${season}.${language}${rest}", false),

	// Most Chinese anime releases contain additional brackets/separators for chinese and non-chinese titles, remove junk and replace with normal anime pattern
	newRegexReplace(`^\[(?<subgroup>[^\]]+)\](?:\s?★[^\[ -]+\s?)?\[?(?:(?<chinesetitle>(?=[^\]]*?[一-鿌])[^\]]*?)(?:\]\[|\s*[_/·]\s*)){0,2}(?<title>[^\]]+?)\]?(?:\[\d{4}\])?\[第?(?<episode>[0-9]{1,4}(?:-[0-9]{1,4})?)(?:话|集)?(?: ?END|完| ?Fin)?\]`, "[${subgroup}] ${title} - ${episode} ", false),

	// Some Chinese anime releases contain both Chinese and English titles, remove the Chinese title first and if it has S0x as season number, convert it to Sx
	newRegexReplace(`^\[(?<subgroup>[^\]]+)\](?:\s)(?:(?<chinesetitle>(?=[^\]]*?[一-鿌])[^\]]*?)(?:\s/\s))(?<title>[^\[\]]+?)(?:\s(?:S?(?<!\d+)((0)(?<season>\d)|(?<season>[1-9]\d))(?!\d+)))(?:[- ]+)(?<episode>[0-9]+(?:-[0-9]+)?)话?(?:END|完)?`, "[${subgroup}] ${title} S${season} - ${episode} ", false),

	// Some Chinese anime releases contain both English and Chinese titles, remove the Chinese title and replace with normal anime pattern
	newRegexReplace(`^\[(?<subgroup>[^\]]+)\](?:\s)(?:(?<title>[^\]]+?)(?:\s/\s))(?<chinesetitle>(?=[^\]]*?[一-鿌])[^\]]*?)(?:[- ]+)(?<episode>[0-9]+(?:-[0-9]+)?(?![a-z]))话?(?:END|完)?`, "[${subgroup}] ${title} - ${episode} ", false),

	// Some Chinese anime releases contain both Chinese and English titles, remove the Chinese title and replace with normal anime pattern
	newRegexReplace(`^\[(?<subgroup>[^\]]+)\](?:\s)(?:(?<chinesetitle>(?=[^\]]*?[一-鿌])[^\]]*?)(?:\s/\s))(?<title>[^\]]+?)(?:[- ]+)(?<episode>[0-9]+(?:-[0-9]+)?(?![a-z]))话?(?:END|完)?`, "[${subgroup}] ${title} - ${episode} ", false),

	// GM-Team releases with lots of square brackets
	newRegexReplace(`^\[(?<subgroup>[^\]]+)\](?:(?<chinesubgroup>\[(?=[^\]]*?[一-鿌])[^\]]*\])+)\[(?<title>[^\]]+?)\](?<junk>\[[^\]]+\])*\[(?<episode>[0-9]+(?:-[0-9]+)?)( END| Fin)?\]`, "[${subgroup}] ${title} - ${episode} ", false),

	// Some Chinese anime releases contain both Chinese and English titles separated by | instead of /, remove the Chinese title and replace with normal anime pattern
	newRegexReplace(`^\[(?<subgroup>[^\]]+)\](?:\s)(?:(?<chinesetitle>(?=[^\]]*?[一-鿌])[^\]]*?)(?:\s\|\s))(?<title>[^\]]+?)(?:[- ]+)(?<episode>[0-9]+(?:-[0-9]+)?(?![a-z]))话?(?:END|完)?`, "[${subgroup}] ${title} - ${episode} ", false),

	// Spanish releases with information in brackets
	newRegexReplace(`^(?<title>.+?(?=[ ._-]\()).+?\((?<year>\d{4})\/(?<info>S[^\/]+)`, "${title} (${year}) - ${info} ", false),
}

var pathPreSubstitutionRegex = []regexReplace{
	// Season and episode number separated by a space (S02 01)
	newRegexReplace(`(?<separator>^|[-_. ])S(?<season>(?<!\d+)\d{1,2}(?!\d+)) (?<episode>(?<!\d+)\d{1,2}(?!\d+))(?!\d+)`, "${separator}S${season}E${episode}", true),
}

var (
	websitePrefixRegex = newRegexReplace(`^(?:(?:\[|\()\s*)?(?:www\.)?[-a-z0-9-]{1,256}\.(?<!Naruto-Kun\.)(?:[a-z]{2,6}\.[a-z]{2,6}|xn--[a-z0-9-]{4,}|[a-z]{2,})\b(?:\s*(?:\]|\))|[ -]{2,})[ -]*`, "", true)

	websitePostfixRegex = newRegexReplace(`(?:\[\s*)?(?:www\.)?[-a-z0-9-]{1,256}\.(?:xn--[a-z0-9-]{4,}|[a-z]{2,6})\b(?:\s*\])$`, "", true)

	cleanTorrentSuffixRegex = newRegexReplace(`\[(?:ettv|rartv|rarbg|cttv|publichd)\]$`, "", true)
)

// FileExtensions.cs

var fileExtensionRegex = arr.Re(`\.[a-z0-9]{2,4}$`, true)

// usenetExtensions and mediaFileExtensions are FileExtensions.UsenetExtensions and the
// keys of MediaFileExtensions.FileExtensions (src/NzbDrone.Core/MediaFiles/MediaFileExtensions.cs).
var usenetExtensions = map[string]bool{".par2": true, ".nzb": true}

var mediaFileExtensions = map[string]bool{
	".webm": true,
	".m4v":  true, ".3gp": true, ".nsv": true, ".ty": true, ".strm": true, ".rm": true,
	".rmvb": true, ".m3u": true, ".ifo": true, ".mov": true, ".qt": true, ".divx": true,
	".xvid": true, ".bivx": true, ".nrg": true, ".pva": true, ".wmv": true, ".asf": true,
	".asx": true, ".ogm": true, ".ogv": true, ".m2v": true, ".avi": true, ".bin": true,
	".dat": true, ".dvr-ms": true, ".mpg": true, ".mpeg": true, ".mp4": true, ".avc": true,
	".vp3": true, ".svq3": true, ".nuv": true, ".viv": true, ".dv": true, ".fli": true,
	".flv": true, ".wpl": true,
	".img": true, ".iso": true, ".vob": true,
	".mkv": true, ".ts": true, ".wtv": true,
	".m2ts": true,
}
