// Ported from Sonarr and Radarr (GPL-3.0) to Go for arrgo.
//
//	Sonarr src/NzbDrone.Core/Parser/LanguageParser.cs and Parser/Model/SubtitleTitleInfo.cs
//	       (commit a9236f8c8240f11fdc55a66b359a277e34677c4e)
//	Radarr src/NzbDrone.Core/Parser/LanguageParser.cs and Parser/Model/SubtitleTitleInfo.cs
//	       (commit 9deb1d9d5e6db63a3e072b16a21a49554516e47e)
//
// Copyright (c) Team Sonarr / Team Radarr; ported to Go for arrgo.

package language

import (
	"strconv"
	"strings"
	"time"

	"github.com/dlclark/regexp2"

	"github.com/macklus/arrgo/internal/media/parse/arr"
)

// compile builds an upstream pattern with options the shared arr.Pattern does not cover
// (RegexOptions.IgnorePatternWhitespace), with the same match timeout.
func compile(expr string, opts regexp2.RegexOptions) *regexp2.Regexp {
	re := regexp2.MustCompile(expr, opts)
	re.MatchTimeout = 200 * time.Millisecond
	return re
}

// Sonarr patterns. RegexOptions.CultureInvariant has no regexp2 equivalent: regexp2
// always folds case with the invariant Unicode tables.
var (
	tvCleanSeriesTitleRegex = arr.Re(`.*?[_. ](S\d{2}(?:E\d{2,4})*[_. ].*)`, true)

	tvLanguagesOnlyRegex = `(?<english>\b(?:ing|eng)\b)|(?<italian>\b(?:ita|italian)\b)|(?<german>(?:swiss)?german\b|videomann|ger[. ]dub|\bger\b)|(?<flemish>flemish)|(?<greek>greek)|(?<french>(?:_|\b)(?:FR|VF|VF2|VFF|VFI|VFQ|TRUEFRENCH|FRENCH|FRE|FRA)(?:_|\b))|(?<russian>\b(?:rus|ru)\b)|(?<hungarian>\b(?:HUNDUB|HUN)\b)|(?<hebrew>\bHebDub\b)|(?<polish>\b(?:PL\W?DUB|DUB\W?PL|LEK\W?PL|PL\W?LEK)\b)|(?<chinese>\[(?:CH[ST]|BIG5|GB)\]|简|繁|字幕|国语音轨[.+])|(?<bulgarian>\bbgaudio\b)|(?<spanish>\b(?:español|castellano|esp|spa(?!\(Latino\)))\b)|(?<ukrainian>\b(?:\dx?)?(?:ukr))|(?<thai>\b(?:THAI)\b)|(?<romanian>\b(?:RoDubbed|ROMANIAN)\b)|(?<catalan>[-,. ]cat[. ](?:DD|subs)|\b(?:catalan|catalán)\b)|(?<latvian>\b(?:lat|lav|lv)\b)|(?<turkish>\b(?:tur)\b)|(?<urdu>\burdu\b)|(?<romansh>\b(?:romansh|rumantsch|romansch)\b)|(?<georgian>\b(?:geo|ka|kat|georgian)\b)|(?<irish>\b(?:irish|gaeilge)\b)|(?<japanese>\(JA\)|JAP|JPN)|(?<portuguese>[_. ]por[_. ])|(?<original>\b(?:orig|original)\b)`

	// Upstream builds it with string interpolation of LanguagesOnlyRegex (its ToString is
	// the pattern text): @$"(?:{LanguagesOnlyRegex})(?!(?:[-_. ](?:{LanguagesOnlyRegex}))*[-_. ]subs?)".
	tvLanguageRegex = arr.Re(`(?:`+tvLanguagesOnlyRegex+`)(?!(?:[-_. ](?:`+tvLanguagesOnlyRegex+`))*[-_. ]subs?)`, true)

	tvCaseSensitiveLanguageRegex = arr.Re(`(?:(?i)(?<!SUB[\W|_|^]))(?:(?<lithuanian>\bLT\b)|(?<czech>\bCZ\b)|(?<polish>\bPL\b)|(?<bulgarian>\bBG\b)|(?<slovak>\bSK\b)|(?<german>\bDE\b))(?:(?i)(?![\W|_|^]SUB))`, false)
)

// Radarr patterns.
var (
	movieLanguageRegex = compile(`(?:\W|_|^)(?<english>\beng\b)|
                                                                            (?<italian>\b(?:ita|italian)\b)|
                                                                            (?<german>(?:swiss)?german\b|videomann|ger[. ]dub|\bger\b)|
                                                                            (?<flemish>flemish)|
                                                                            (?<bulgarian>bgaudio)|
                                                                            (?<romanian>rodubbed)|
                                                                            (?<brazilian>\b(dublado|pt-BR)\b)|
                                                                            (?<greek>greek)|
                                                                            (?<french>\b(?:FR|VO|VF|VFF|VFQ|VFI|VF2|TRUEFRENCH|FRENCH|FRE|FRA)\b)|
                                                                            (?<russian>\b(?:rus|ru)\b)|
                                                                            (?<hungarian>\b(?:HUNDUB|HUN)\b)|
                                                                            (?<hebrew>\b(?:HebDub|HebDubbed)\b)|
                                                                            (?<polish>\b(?:PL\W?DUB|DUB\W?PL|LEK\W?PL|PL\W?LEK)\b)|
                                                                            (?<chinese>\[(?:CH[ST]|BIG5|GB)\]|简|繁|字幕)|
                                                                            (?<ukrainian>(?:(?:\dx)?UKR))|
                                                                            (?<spanish>\b(?:español|castellano)\b)|
                                                                            (?<catalan>\b(?:catalan?|catalán|català)\b)|
                                                                            (?<latvian>\b(?:lat|lav|lv)\b)|
                                                                            (?<telugu>\btel\b)|
                                                                            (?<vietnamese>\bVIE\b)|
                                                                            (?<japanese>\bJAP\b)|
                                                                            (?<korean>\bKOR\b)|
                                                                            (?<urdu>\burdu\b)|
                                                                            (?<romansh>\b(?:romansh|rumantsch|romansch)\b)|
                                                                            (?<mongolian>\b(?:mongolian|khalkha)\b)|
                                                                            (?<georgian>\b(?:georgian|geo|ka|kat)\b)|
                                                                            (?<irish>\b(?:irish|gaeilge)\b)|
                                                                            (?<original>\b(?:orig|original)\b)`, regexp2.IgnoreCase|regexp2.IgnorePatternWhitespace)

	movieCaseSensitiveLanguageRegex = compile(`(?:(?i)(?<!SUB[\W|_|^]))(?:(?<english>\bEN\b)|
                                                                                                          (?<lithuanian>\bLT\b)|
                                                                                                          (?<czech>\bCZ\b)|
                                                                                                          (?<polish>\bPL\b)|
                                                                                                          (?<bulgarian>\bBG\b)|
                                                                                                          (?<slovak>\bSK\b)|
                                                                                                          (?<german>\bDE\b)|
                                                                                                          (?<spanish>\b(?<!DTS[._ -])ES\b))(?:(?i)(?![\W|_|^]SUB))`, regexp2.IgnorePatternWhitespace)
)

// Patterns identical in Sonarr and Radarr.
var (
	germanDualLanguageRegex  = arr.Re(`(?<!WEB[-_. ]?)\bDL\b`, true)
	germanMultiLanguageRegex = arr.Re(`\bML\b`, true)

	subtitleLanguageRegex = arr.Re(`.+?([-_. ](?<tags>forced|foreign|default|cc|psdh|sdh))*[-_. ](?<iso_code>[a-z]{2,3})([-_. ](?<tags>forced|foreign|default|cc|psdh|sdh))*$`, true)

	subtitleLanguageTitleRegex = arr.Re(`.+?(\.((?<tags1>forced|foreign|default|cc|psdh|sdh)|(?<iso_code>[a-z]{2,3})))*[-_. ](?<title>[^.]*)(\.((?<tags2>forced|foreign|default|cc|psdh|sdh)|(?<iso_code>[a-z]{2,3})))*$`, true)

	subtitleTitleRegex = arr.Re(`^((?<title>.+) - )?(?<copy>(?<!\d+)\d{1,3}(?!\d+))$`, false)
)

// containsRule is one `lowerTitle.Contains(...)` check of ParseLanguages.
type containsRule struct {
	words []string
	lang  Language
}

// tvContains are Sonarr's checks before the regexes, in order.
var tvContains = []containsRule{
	{[]string{"spanish"}, Spanish},
	{[]string{"danish"}, Danish},
	{[]string{"dutch"}, Dutch},
	{[]string{"japanese"}, Japanese},
	{[]string{"icelandic"}, Icelandic},
	{[]string{"mandarin", "cantonese", "chinese"}, Chinese},
	{[]string{"korean"}, Korean},
	{[]string{"russian"}, Russian},
	{[]string{"polish"}, Polish},
	{[]string{"vietnamese"}, Vietnamese},
	{[]string{"swedish"}, Swedish},
	{[]string{"norwegian"}, Norwegian},
	{[]string{"finnish"}, Finnish},
	{[]string{"turkish"}, Turkish},
	{[]string{"portuguese"}, Portuguese},
	{[]string{"hungarian"}, Hungarian},
	{[]string{"hebrew"}, Hebrew},
	{[]string{"arabic"}, Arabic},
	{[]string{"hindi"}, Hindi},
	{[]string{"malayalam"}, Malayalam},
	{[]string{"ukrainian"}, Ukrainian},
	{[]string{"bulgarian"}, Bulgarian},
	{[]string{"slovak"}, Slovak},
	{[]string{"brazilian", "dublado"}, PortugueseBrazil},
	{[]string{"latino"}, SpanishLatino},
	{[]string{"latvian"}, Latvian},
	{[]string{"azerbaijani", "azerbaijan"}, Azerbaijani},
	{[]string{"uzbek", "uzbekistan"}, Uzbek},
}

// movieContains are Radarr's checks before the regexes, in order.
var movieContains = []containsRule{
	{[]string{"english"}, English},
	{[]string{"spanish"}, Spanish},
	{[]string{"danish"}, Danish},
	{[]string{"dutch"}, Dutch},
	{[]string{"japanese"}, Japanese},
	{[]string{"icelandic"}, Icelandic},
	{[]string{"mandarin", "cantonese", "chinese"}, Chinese},
	{[]string{"korean"}, Korean},
	{[]string{"russian"}, Russian},
	{[]string{"romanian"}, Romanian},
	{[]string{"hindi"}, Hindi},
	{[]string{"arabic"}, Arabic},
	{[]string{"thai"}, Thai},
	{[]string{"bulgarian"}, Bulgarian},
	{[]string{"polish"}, Polish},
	{[]string{"vietnamese"}, Vietnamese},
	{[]string{"swedish"}, Swedish},
	{[]string{"norwegian"}, Norwegian},
	{[]string{"finnish"}, Finnish},
	{[]string{"turkish"}, Turkish},
	{[]string{"portuguese"}, Portuguese},
	{[]string{"brazilian"}, PortugueseBrazil},
	{[]string{"hungarian"}, Hungarian},
	{[]string{"hebrew"}, Hebrew},
	{[]string{"ukrainian"}, Ukrainian},
	{[]string{"persian"}, Persian},
	{[]string{"bengali"}, Bengali},
	{[]string{"slovak"}, Slovak},
	{[]string{"latvian"}, Latvian},
	{[]string{"latino"}, SpanishLatino},
	{[]string{"tamil"}, Tamil},
	{[]string{"telugu"}, Telugu},
	{[]string{"malayalam"}, Malayalam},
	{[]string{"kannada"}, Kannada},
	{[]string{"albanian"}, Albanian},
	{[]string{"afrikaans"}, Afrikaans},
	{[]string{"marathi"}, Marathi},
	{[]string{"tagalog"}, Tagalog},
}

func applyContains(rules []containsRule, lowerTitle string, out []Language) []Language {
	for _, r := range rules {
		for _, w := range r.words {
			if strings.Contains(lowerTitle, w) {
				out = append(out, r.lang)
				break
			}
		}
	}
	return out
}

// groupRule maps a named group of a language regex to its language.
type groupRule struct {
	group string
	lang  Language
}

// tvCaseSensitiveGroups, tvGroups, movieCaseSensitiveGroups and movieGroups follow the
// order of the `if (match.Groups[...])` checks upstream. Sonarr also checks a "dutch"
// group its pattern does not have (never matches); it is kept for fidelity.
var (
	tvCaseSensitiveGroups = []groupRule{
		{"lithuanian", Lithuanian}, {"czech", Czech}, {"polish", Polish},
		{"bulgarian", Bulgarian}, {"slovak", Slovak}, {"german", German},
	}
	tvGroups = []groupRule{
		{"english", English}, {"italian", Italian}, {"german", German}, {"flemish", Flemish},
		{"greek", Greek}, {"french", French}, {"russian", Russian}, {"dutch", Dutch},
		{"hungarian", Hungarian}, {"hebrew", Hebrew}, {"polish", Polish}, {"chinese", Chinese},
		{"bulgarian", Bulgarian}, {"ukrainian", Ukrainian}, {"spanish", Spanish}, {"thai", Thai},
		{"romanian", Romanian}, {"catalan", Catalan}, {"latvian", Latvian}, {"turkish", Turkish},
		{"urdu", Urdu}, {"romansh", Romansh}, {"georgian", Georgian}, {"irish", Irish},
		{"japanese", Japanese}, {"portuguese", Portuguese}, {"original", Original},
	}
	movieCaseSensitiveGroups = []groupRule{
		{"english", English}, {"lithuanian", Lithuanian}, {"czech", Czech}, {"polish", Polish},
		{"bulgarian", Bulgarian}, {"slovak", Slovak}, {"spanish", Spanish}, {"german", German},
	}
	movieGroups = []groupRule{
		{"english", English}, {"italian", Italian}, {"german", German}, {"flemish", Flemish},
		{"greek", Greek}, {"french", French}, {"russian", Russian}, {"bulgarian", Bulgarian},
		{"brazilian", PortugueseBrazil}, {"dutch", Dutch}, {"hungarian", Hungarian},
		{"hebrew", Hebrew}, {"polish", Polish}, {"chinese", Chinese}, {"spanish", Spanish},
		{"catalan", Catalan}, {"ukrainian", Ukrainian}, {"latvian", Latvian},
		{"romanian", Romanian}, {"telugu", Telugu}, {"vietnamese", Vietnamese},
		{"japanese", Japanese}, {"korean", Korean}, {"urdu", Urdu}, {"romansh", Romansh},
		{"mongolian", Mongolian}, {"georgian", Georgian}, {"irish", Irish},
		{"original", Original},
	}
)

// applyGroups adds the language of every group that matched (Group.Success, which for
// these patterns is the same as Captures.Any()).
func applyGroups(m *regexp2.Match, rules []groupRule, out []Language) []Language {
	for _, r := range rules {
		if arr.Ok(arr.Group(m, r.group)) {
			out = append(out, r.lang)
		}
	}
	return out
}

// ParseLanguages is upstream LanguageParser.ParseLanguages for an app.
func ParseLanguages(app App, title string) []Language {
	if app == Movie {
		return ParseMovie(title)
	}
	return ParseTV(title)
}

// ParseTV is Sonarr's LanguageParser.ParseLanguages.
func ParseTV(title string) []Language {
	// CleanSeriesTitleRegex: RegexReplace.TryReplace, stop at the first that matched.
	if arr.IsMatch(tvCleanSeriesTitleRegex, title) {
		title = arr.Replace(tvCleanSeriesTitleRegex, title, "$1")
	}

	lowerTitle := strings.ToLower(title)
	languages := applyContains(tvContains, lowerTitle, nil)

	// RegexLanguage: the case-sensitive regex is matched once (Regex.Match), the
	// case-insensitive one everywhere (Regex.Matches).
	if m := arr.Match(tvCaseSensitiveLanguageRegex, title); m != nil {
		languages = applyGroups(m, tvCaseSensitiveGroups, languages)
	}
	for _, m := range arr.Matches(tvLanguageRegex, title) {
		languages = applyGroups(m, tvGroups, languages)
	}

	if strings.Contains(lowerTitle, "english") {
		languages = append(languages, English)
	}

	return finish(languages, title)
}

// ParseMovie is Radarr's LanguageParser.ParseLanguages.
func ParseMovie(title string) []Language {
	lowerTitle := strings.ToLower(title)
	languages := applyContains(movieContains, lowerTitle, nil)

	// Case-sensitive
	for _, m := range arr.Matches(movieCaseSensitiveLanguageRegex, title) {
		languages = applyGroups(m, movieCaseSensitiveGroups, languages)
	}

	// Case-insensitive
	for _, m := range arr.Matches(movieLanguageRegex, title) {
		languages = applyGroups(m, movieGroups, languages)
	}

	return finish(languages, title)
}

// finish is the common tail of ParseLanguages: Unknown when empty, the German DL / ML
// rules, then DistinctBy id.
func finish(languages []Language, title string) []Language {
	if len(languages) == 0 {
		languages = append(languages, Unknown)
	}

	if len(languages) == 1 && languages[0] == German {
		if arr.IsMatch(germanDualLanguageRegex, title) {
			// Adding original language because the release title contains German DL tag
			languages = append(languages, Original)
		} else if arr.IsMatch(germanMultiLanguageRegex, title) {
			// Adding original language and English because the release title contains German ML tag
			languages = append(languages, Original, English)
		}
	}

	return distinct(languages)
}

func distinct(langs []Language) []Language {
	out := make([]Language, 0, len(langs))
	for _, l := range langs {
		dup := false
		for _, o := range out {
			if o == l {
				dup = true
				break
			}
		}
		if !dup {
			out = append(out, l)
		}
	}
	return out
}

// SubtitleTitleInfo is upstream Parser.Model.SubtitleTitleInfo. RawTitle and Title are
// nil where upstream has null.
type SubtitleTitleInfo struct {
	LanguageTags []string
	Language     Language
	RawTitle     *string
	Title        *string
	Copy         int
	TitleFirst   bool
}

// fileNameWithoutExtension is .NET Path.GetFileNameWithoutExtension; both '/' and '\'
// count as directory separators.
func fileNameWithoutExtension(path string) string {
	if i := strings.LastIndexAny(path, `/\`); i >= 0 {
		path = path[i+1:]
	}
	if i := strings.LastIndexByte(path, '.'); i >= 0 {
		path = path[:i]
	}
	return path
}

// captures returns every capture of a group (C# Group.Captures).
func captures(m *regexp2.Match, name string) []regexp2.Capture {
	g := arr.Group(m, name)
	if g == nil {
		return nil
	}
	return g.Captures
}

// ParseSubtitleLanguage is upstream LanguageParser.ParseSubtitleLanguage.
func ParseSubtitleLanguage(app App, fileName string) Language {
	simpleFilename := fileNameWithoutExtension(fileName)

	if m := arr.Match(subtitleLanguageRegex, simpleFilename); m != nil {
		isoCode := arr.Val(arr.Group(m, "iso_code"))
		if iso := Find(app, strings.ToLower(isoCode)); iso != nil {
			return iso.Language
		}
		return Unknown
	}

	lower := strings.ToLower(simpleFilename)
	for _, l := range All(app) {
		if strings.HasSuffix(lower, strings.ToLower(l.String())) {
			return l
		}
	}

	// Unable to parse language from subtitle file
	return Unknown
}

// ParseLanguageTags is upstream LanguageParser.ParseLanguageTags (identical in Sonarr
// and Radarr): the lower-cased forced/foreign/default/cc/psdh/sdh tags.
func ParseLanguageTags(fileName string) []string {
	simpleFilename := fileNameWithoutExtension(fileName)
	m := arr.Match(subtitleLanguageRegex, simpleFilename)
	tags := []string{}
	for _, c := range captures(m, "tags") {
		if v := c.String(); v != "" {
			tags = append(tags, strings.ToLower(v))
		}
	}
	return tags
}

// ParseBasicSubtitle is upstream LanguageParser.ParseBasicSubtitle.
func ParseBasicSubtitle(app App, fileName string) SubtitleTitleInfo {
	return SubtitleTitleInfo{
		TitleFirst:   false,
		LanguageTags: ParseLanguageTags(fileName),
		Language:     ParseSubtitleLanguage(app, fileName),
	}
}

// ParseSubtitleLanguageInformation is upstream LanguageParser.ParseSubtitleLanguageInformation:
// language, tags and title of a subtitle file name such as "Movie.title.default.eng.ass".
func ParseSubtitleLanguageInformation(app App, fileName string) SubtitleTitleInfo {
	simpleFilename := fileNameWithoutExtension(fileName)
	m := arr.Match(subtitleLanguageTitleRegex, simpleFilename)

	if !arr.Ok(arr.Group(m, "title")) || len(captures(m, "iso_code")) != 1 {
		// Could not parse a title from subtitle file. Falling back to parsing without title.
		return ParseBasicSubtitle(app, fileName)
	}

	isoCode := arr.Val(arr.Group(m, "iso_code"))
	lang := Unknown
	if iso := Find(app, strings.ToLower(isoCode)); iso != nil {
		lang = iso.Language
	}

	// tags1.Captures.Union(tags2.Captures): Capture has reference equality, so the union
	// is a concatenation.
	tags := []string{}
	for _, c := range append(captures(m, "tags1"), captures(m, "tags2")...) {
		if v := c.String(); v != "" {
			tags = append(tags, strings.ToLower(v))
		}
	}
	rawTitle := arr.Val(arr.Group(m, "title"))

	info := SubtitleTitleInfo{
		TitleFirst:   len(captures(m, "tags1")) == 0,
		LanguageTags: tags,
		RawTitle:     &rawTitle,
		Language:     lang,
	}
	UpdateTitleAndCopyFromTitle(&info)
	return info
}

// UpdateTitleAndCopyFromTitle is upstream LanguageParser.UpdateTitleAndCopyFromTitle:
// splits "Title - 2" into the title and the copy number.
func UpdateTitleAndCopyFromTitle(info *SubtitleTitleInfo) {
	if info.RawTitle == nil {
		info.Title = nil
		info.Copy = 0
		return
	}
	if m := arr.Match(subtitleTitleRegex, *info.RawTitle); m != nil {
		info.Title = nil
		if g := arr.Group(m, "title"); arr.Ok(g) {
			t := arr.Val(g)
			info.Title = &t
		}
		// int.Parse would throw on non-ASCII digits (\d is Unicode); treat them as 0.
		info.Copy, _ = strconv.Atoi(arr.Val(arr.Group(m, "copy")))
		return
	}
	t := *info.RawTitle
	info.Title = &t
	info.Copy = 0
}
