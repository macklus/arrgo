// Ported from Radarr (GPL-3.0): src/NzbDrone.Core/Parser/Parser.cs and
// src/NzbDrone.Core/Parser/ParserCommon.cs, commit 9deb1d9d5e6db63a3e072b16a21a49554516e47e.
// Every regular expression is copied verbatim from the C# source (verbatim strings
// `@"..."` become Go raw strings), in the same order and with the same options.

package movie

import (
	"github.com/dlclark/regexp2"

	"github.com/macklus/arrgo/internal/media/parse/arr"
)

// editionExpr is EditionRegex. C# concatenates the Regex object into other patterns,
// which calls Regex.ToString() and so inserts this exact source text.
const editionExpr = `\(?\b(?<edition>(((Recut.|Extended.|Ultimate.)?(Director.?s|Collector.?s|Theatrical|Ultimate|Extended|Despecialized|(Special|Rouge|Final|Assembly|Imperial|Diamond|Signature|Hunter|Rekall)(?=(.(Cut|Edition|Version)))|\d{2,3}(th)?.Anniversary)(?:.(Cut|Edition|Version))?(.(Extended|Uncensored|Remastered|Unrated|Uncut|Open.?Matte|IMAX|Fan.?Edit))?|((Uncensored|Remastered|Unrated|Uncut|Open?.Matte|IMAX|Fan.?Edit|Restored|((2|3|4)in1))))))\b\)?`

// TitlePatterns returns ReportMovieTitleRegex: the movie title/year patterns tried in
// order against every release name. Names are unique (2-digit index prefix) because
// arrgo stores them keyed by name so admins can disable them.
func TitlePatterns() []arr.Pattern {
	return []arr.Pattern{
		{
			Name:       "01 Anime [Subgroup] with year explicitly in parentheses",
			Expr:       `^(?:\[(?<subgroup>.+?)\][-_. ]?)(?<title>(?![(\[]).+?)\s*\((?<year>(1(8|9)|20)\d{2})\).*?(?<hash>\[\w{8}\])?(?:$|\.)`,
			IgnoreCase: true,
		},
		{
			Name:       "02 Anime [Subgroup] and Year",
			Expr:       `^(?:\[(?<subgroup>.+?)\][-_. ]?)(?<title>(?![(\[]).+?)?(?:(?:[-_\W](?<![)\[!]))*(?<year>(1(8|9)|20)\d{2}(?!p|i|x|\d+|\]|\W\d+)))+.*?(?<hash>\[\w{8}\])?(?:$|\.)`,
			IgnoreCase: true,
		},
		{
			Name:       "03 Anime [Subgroup] no year, versioned title, hash",
			Expr:       `^(?:\[(?<subgroup>.+?)\][-_. ]?)(?<title>(?![(\[]).+?)((v)(?:\d{1,2})(?:([-_. ])))(\[.*)?(?:[\[(][^])])?.*?(?<hash>\[\w{8}\])(?:$|\.)`,
			IgnoreCase: true,
		},
		{
			Name:       "04 Anime [Subgroup] no year, info in double sets of brackets, hash",
			Expr:       `^(?:\[(?<subgroup>.+?)\][-_. ]?)(?<title>(?![(\[]).+?)(\[.*).*?(?<hash>\[\w{8}\])(?:$|\.)`,
			IgnoreCase: true,
		},
		{
			Name:       "05 Anime [Subgroup] no year, info in parentheses or brackets, hash",
			Expr:       `^(?:\[(?<subgroup>.+?)\][-_. ]?)(?<title>(?![(\[]).+)(?:[\[(][^])]).*?(?<hash>\[\w{8}\])(?:$|\.)`,
			IgnoreCase: true,
		},
		{
			Name:       "06 German or TrueFrench tracker formats (missing year, ...)",
			Expr:       `^(?<title>(?![(\[]).+?)((\W|_))(` + editionExpr + `.{1,3})?(?:(?<!(19|20)\d{2}.*?)(?<!(?:Good|The)[_ .-])(German|TrueFrench))(.+?)(?=((19|20)\d{2}|$))(?<year>(19|20)\d{2}(?!p|i|\d+|\]|\W\d+))?(\W+|_|$)(?!\\)`,
			IgnoreCase: true,
		},
		{
			Name:       "07 Special, Despecialized, etc. Edition Movies, e.g. Mission.Impossible.3.Special.Edition.2011",
			Expr:       `^(?<title>(?![(\[]).+?)?(?:(?:[-_\W](?<![)\[!]))*` + editionExpr + `.{1,3}(?<year>(1(8|9)|20)\d{2}(?!p|i|\d+|\]|\W\d+)))+(\W+|_|$)(?!\\)`,
			IgnoreCase: true,
		},
		// Upstream keeps a commented-out "Mission.Impossible.3.2011.Special.Edition"
		// pattern here ("Seems to slow down parsing heavily"); it is not active, so it
		// is not ported.
		{
			Name:       "08 Normal movie format, e.g. Mission.Impossible.3.2011",
			Expr:       `^(?<title>(?![(\[]).+?)?(?:(?:[-_\W](?<![)\[!]))*(?<year>(1(8|9)|20)\d{2}(?!p|i|(1(8|9)|20)\d{2}|\]|\W+(1(8|9)|20)\d{2})))+(\W+|_|$)(?!\\)`,
			IgnoreCase: true,
		},
		{
			Name:       "09 PassThePopcorn torrent names, e.g. Star.Wars[PassThePopcorn]",
			Expr:       `^(?<title>.+?)?(?:(?:[-_\W](?<![()\[!]))*(?<year>(\[\w *\])))+(\W+|_|$)(?!\\)`,
			IgnoreCase: true,
		},
		{
			Name:       "10 Years in square brackets",
			Expr:       `^(?<title>(?![(\[]).+?)?(?:(?:[-_\W](?<![)!]))*(?<year>(1(8|9)|20)\d{2}(?!p|i|\d+|\W\d+)))+(\W+|_|$)(?!\\)`,
			IgnoreCase: true,
		},
		{
			Name:       "11 Last resort for movies with ( or [ in their title",
			Expr:       `^(?<title>.+?)?(?:(?:[-_\W](?<![)\[!]))*(?<year>(1(8|9)|20)\d{2}(?!p|i|\d+|\]|\W\d+)))+(\W+|_|$)(?!\\)`,
			IgnoreCase: true,
		},
	}
}

// FolderPatterns returns ReportMovieTitleFolderRegex: patterns tried after
// TitlePatterns only when the name is a folder (isDir).
func FolderPatterns() []arr.Pattern {
	return []arr.Pattern{
		{
			Name: "12 Folder: year comes first",
			Expr: `^(?:(?:[-_\W](?<![)!]))*(?<year>(19|20)\d{2}(?!p|i|\d+|\W\d+)))+(\W+|_|$)(?<title>.+?)?$`,
		},
	}
}

var (
	reportEditionRegex = arr.Re(`^.+?`+editionExpr, true)

	// hardcodedSubsRegex is compiled with IgnorePatternWhitespace, which arr.Re does
	// not offer.
	hardcodedSubsRegex = compileOpts(`\b((?<hcsub>(\w+(?<!SOFT|MULTI|HORRIBLE)SUBS?))|(?<hc>(HC|SUBBED)))\b`,
		regexp2.IgnoreCase|regexp2.IgnorePatternWhitespace)

	rejectHashedReleasesRegex = []*regexp2.Regexp{
		// Generic match for md5 and mixed-case hashes.
		arr.Re(`^[0-9a-zA-Z]{32}`, false),
		// Generic match for shorter lower-case hashes.
		arr.Re(`^[a-z0-9]{24}$`, false),
		// Format seen on some NZBGeek releases.
		arr.Re(`^[A-Z]{11}\d{3}$`, false),
		arr.Re(`^[a-z]{12}\d{3}$`, false),
		// Backup filename (unknown origins).
		arr.Re(`^Backup_\d{5,}S\d{2}-\d{2}$`, false),
		// 123 - started appearing December 2014.
		arr.Re(`^123$`, false),
		// abc - started appearing January 2015.
		arr.Re(`^abc$`, true),
		// abc - started appearing 2020.
		arr.Re(`^abc[-_. ]xyz`, true),
		// b00bs - started appearing January 2015.
		arr.Re(`^b00bs$`, true),
	}

	// reversedTitleRegex detects whether the title was reversed.
	reversedTitleRegex = arr.Re(`(?:^|[-._ ])(p027|p0801)[-._ ]`, false)

	// alternativeTitleRegex splits movie titles that contain `AKA`.
	alternativeTitleRegex = arr.Re(`[ ]+(?:AKA|\/)[ ]+`, true)

	// bracketedAlternativeTitleRegex unbrackets alternative titles.
	bracketedAlternativeTitleRegex = arr.Re(`(.*) \([ ]*AKA[ ]+(.*)\)`, true)

	normalizeAlternativeTitleRegex = arr.Re(`[ ]+(?:A\.K\.A\.)[ ]+`, true)

	normalizeRegex = arr.Re(`((?:\b|_)(?<!^|[^a-zA-Z0-9_']\w[^a-zA-Z0-9_'])([aà](?!$|[^a-zA-Z0-9_']\w[^a-zA-Z0-9_'])|an|the|and|or|of)(?!$)(?:\b|_))|\W|_`, true)

	reportImdbID = arr.Re(`(?<imdbid>tt\d{7,8})`, true)
	reportTmdbID = arr.Re(`tmdb(id)?-(?<tmdbid>\d+)`, true)

	simpleTitleRegex = arr.Re(`(?:(480|540|576|720|1080|2160)[ip]|[xh][\W_]?26[456]|DD\W?5\W1|[<>?*]|848x480|1280x720|1920x1080|3840x2160|4096x2160|(8|10)b(it)?|10-bit)\s*?(?![a-b0-9])`, true)

	simpleReleaseTitleRegex = arr.Re(`\s*(?:[<>?*|])`, true)

	cleanQualityBracketsRegex = arr.Re(`\[[a-z0-9 ._-]+\]$`, true)

	// YearInTitleRegex, Numbers and _umlautMappings are declared upstream but never
	// used, so they are not ported.

	specialCharRegex        = arr.Re(`(\&|\:|\\|\/)+`, false)
	punctuationRegex        = arr.Re(`[^\w\s]`, false)
	articleWordRegex        = arr.Re(`^(a|an|the)\s`, true)
	specialEpisodeWordRegex = arr.Re(`\b(part|special|edition|christmas)\b\s?`, true)
	duplicateSpacesRegex    = arr.Re(`\s{2,}`, false)

	requestInfoRegex = arr.Re(`^(?:\[.+?\])+`, false)

	multiRegex = arr.Re(`[_. ](?<multi>multi)[_. ]`, true)

	imdbRegex = arr.Re(`^(\d{1,10}|(tt)\d{1,10})$`, false)

	// ParserCommon.cs. PreSubstitutionRegex is an empty array upstream.

	// Valid TLDs http://data.iana.org/TLD/tlds-alpha-by-domain.txt
	websitePrefixRegex = arr.Re(`^(?:(?:\[|\()\s*)?(?:www\.)?[-a-z0-9-]{1,256}\.(?<!Naruto-Kun\.)(?:[a-z]{2,6}\.[a-z]{2,6}|xn--[a-z0-9-]{4,}|[a-z]{2,})\b(?:\s*(?:\]|\))|[ -]{2,})[ -]*`, true)

	websitePostfixRegex = arr.Re(`(?:\[\s*)?(?:www\.)?[-a-z0-9-]{1,256}\.(?:xn--[a-z0-9-]{4,}|[a-z]{2,6})\b(?:\s*\])$`, true)

	cleanTorrentSuffixRegex = arr.Re(`\[(?:ettv|rartv|rarbg|cttv|publichd)\]$`, true)

	// MediaFiles/FileExtensions.cs.
	fileExtensionRegex = arr.Re(`\.[a-z0-9]{2,4}$`, true)

	// Parser.ToUrlSlug.
	slugSpaceRegex   = arr.Re(`\s`, false)
	slugInvalidRegex = arr.Re(`[^a-z0-9\s-_]`, false)
)

// compileOpts compiles a package pattern with explicit regexp2 options and the same
// match timeout as arr.Pattern.Compile.
func compileOpts(expr string, opts regexp2.RegexOptions) *regexp2.Regexp {
	re := regexp2.MustCompile(expr, opts)
	re.MatchTimeout = arr.Re(`x`, false).MatchTimeout
	return re
}
