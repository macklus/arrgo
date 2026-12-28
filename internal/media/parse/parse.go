// Package parse extracts structured data from release titles: title, year, season/episode,
// quality, codec, language, group. The logic follows the ideas of Sonarr/Radarr's parsers
// (read, not copied) in a much smaller form.
package parse

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/macklus/arrgo/internal/core"
)

// Version is stored with every indexed item; bump it when parsing changes so the
// index is re-parsed on start-up.
const Version = 7

var (
	reSep    = regexp.MustCompile(`[._]+`)
	reSpaces = regexp.MustCompile(`\s+`)
	reYear   = regexp.MustCompile(`\b((?:19|20)\d{2})\b`)
	// reBookYear: books may be centuries old, "(1853)" (only in brackets, to tell it from a number in the title).
	reBookYear = regexp.MustCompile(`[(\[]((?:1[0-9]|20)\d{2})[)\]]`)
	reRes      = regexp.MustCompile(`(?i)\b(2160p|4k|uhd|1080p|1080i|720p|576p|480p|360p)\b`)
	reGroup    = regexp.MustCompile(`-\s?([A-Za-z0-9][A-Za-z0-9.]*?)(?:\[[^\]]*\])?(?:\.(?:mkv|mp4|avi|m4v|ts|torrent|nzb))?$`)
	reProper   = regexp.MustCompile(`(?i)\b(proper|repack|rerip|real)\b`)
	reBrackets = regexp.MustCompile(`\[[^\]]*\]|\{[^}]*\}`)
	reExt      = regexp.MustCompile(`(?i)\.(mkv|mp4|avi|m4v|ts|wmv|torrent|nzb|flac|mp3|m4a|epub|mobi|azw3|pdf)$`)

	reMultiEp   = regexp.MustCompile(`(?i)E?(\d{1,4})`)
	reMusicBits = regexp.MustCompile(`(?i)\b(24[\s-]?bit|hi[\s-]?res|flac|mp3|320|256|192|v0|v2|aac|alac|lossless|web|cd|vinyl)\b`)
)

// Clean turns separators into spaces and drops the extension.
func Clean(title string) string {
	t := reExt.ReplaceAllString(strings.TrimSpace(title), "")
	t = reSep.ReplaceAllString(t, " ")
	return strings.TrimSpace(reSpaces.ReplaceAllString(t, " "))
}

// Resolution returns 2160, 1080, 720, 480 or 0.
func Resolution(t string) int {
	m := reRes.FindStringSubmatch(t)
	if m == nil {
		return 0
	}
	switch strings.ToLower(m[1]) {
	case "2160p", "4k", "uhd":
		return 2160
	case "1080p", "1080i":
		return 1080
	case "720p":
		return 720
	default:
		return 480
	}
}

var sourceWords = []struct {
	re  *regexp.Regexp
	src string
}{
	{regexp.MustCompile(`(?i)\b(remux)\b`), "Remux"},
	{regexp.MustCompile(`(?i)\b(blu-?ray|bluray|bd-?rip|br-?rip|bdremux|bd25|bd50|uhd-?bluray)\b`), "Bluray"},
	{regexp.MustCompile(`(?i)\b(web-?dl|webdl|amzn|nf|dsnp|hmax|atvp|itunes|web)\b`), "WEBDL"},
	{regexp.MustCompile(`(?i)\b(web-?rip|webrip)\b`), "WEBRip"},
	{regexp.MustCompile(`(?i)\b(hdtv|pdtv|dsr|tvrip|hdtvrip)\b`), "HDTV"},
	{regexp.MustCompile(`(?i)\b(dvd-?rip|dvd|dvd5|dvd9|dvdr)\b`), "DVD"},
	{regexp.MustCompile(`(?i)\b(cam|camrip|hdcam|ts|telesync|hdts|tc|telecine|workprint)\b`), "CAM"},
}

// HasSource reports whether the title names a video source (WEB, BluRay, HDTV...).
func HasSource(t string) bool {
	for _, sw := range sourceWords {
		if sw.re.MatchString(t) {
			return true
		}
	}
	return false
}

// VideoQuality maps a title to a quality of quality.VideoScale ("" if unknown, "CAM" for cams).
func VideoQuality(t string) string {
	src := ""
	// WEBRip must win over the generic "web" word of WEBDL.
	for _, sw := range sourceWords {
		if sw.re.MatchString(t) {
			if src == "WEBDL" && sw.src == "WEBRip" {
				src = "WEBRip"
				break
			}
			if src == "" {
				src = sw.src
			}
		}
	}
	if src == "CAM" {
		return "CAM"
	}
	res := Resolution(t)
	switch {
	case src == "DVD":
		return "DVD"
	case res == 0 && src == "":
		return ""
	case res == 480 || res == 0 && src == "HDTV":
		return "SDTV"
	case res == 0:
		res = 720 // a WEB/Bluray release without resolution is usually 720p
		if src == "Remux" {
			res = 1080
		}
	}
	if src == "" {
		src = "HDTV" // resolution without source: assume a TV capture, the lowest guess
	}
	return src + "-" + strconv.Itoa(res) + "p"
}

var codecWords = []struct {
	re    *regexp.Regexp
	codec string
}{
	{regexp.MustCompile(`(?i)\b(x265|h[\s.]?265|hevc)\b`), "x265"},
	{regexp.MustCompile(`(?i)\b(x264|h[\s.]?264|avc)\b`), "x264"},
	{regexp.MustCompile(`(?i)\b(av1)\b`), "av1"},
	{regexp.MustCompile(`(?i)\b(xvid|divx)\b`), "xvid"},
}

// Codec returns x265, x264, av1, xvid or "".
func Codec(t string) string {
	for _, c := range codecWords {
		if c.re.MatchString(t) {
			return c.codec
		}
	}
	return ""
}

var langWords = []struct {
	re   *regexp.Regexp
	lang string
}{
	{regexp.MustCompile(`(?i)\b(multi|dual)\b`), "multi"},
	{regexp.MustCompile(`(?i)\b(spanish|castellano|espanol|español|esp|spa|latino)\b`), "es"},
	{regexp.MustCompile(`(?i)\b(french|truefrench|vff|vf|vostfr)\b`), "fr"},
	{regexp.MustCompile(`(?i)\b(german|deutsch|ger)\b`), "de"},
	{regexp.MustCompile(`(?i)\b(italian|ita)\b`), "it"},
	{regexp.MustCompile(`(?i)\b(portuguese|portugues|por|pt-?br)\b`), "pt"},
	{regexp.MustCompile(`(?i)\b(russian|rus)\b`), "ru"},
	{regexp.MustCompile(`(?i)\b(japanese|jap|jpn)\b`), "ja"},
}

// Language returns an ISO-639-1 code, "multi", or "en" when nothing is said.
func Language(t string) string {
	for _, l := range langWords {
		if l.re.MatchString(t) {
			return l.lang
		}
	}
	return "en"
}

var audioWords = []struct {
	re    *regexp.Regexp
	audio string
}{
	{regexp.MustCompile(`(?i)\btrue-?hd\b`), "TrueHD"},
	{regexp.MustCompile(`(?i)\bdts-?hd[\s.-]?ma\b|\bdts-?ma\b`), "DTS-HD MA"},
	{regexp.MustCompile(`(?i)\bdts-?x\b`), "DTS:X"},
	{regexp.MustCompile(`(?i)\bdts-?hd\b`), "DTS-HD"},
	{regexp.MustCompile(`(?i)\bdts\b`), "DTS"},
	{regexp.MustCompile(`(?i)\b(?:ddp|e-?ac-?3|eac3)\d?\b|\bdd\+`), "DD+"},
	{regexp.MustCompile(`(?i)\b(?:dd|ac-?3|dolby(?:[\s.]digital)?)\d?\b`), "AC3"},
	{regexp.MustCompile(`(?i)\baac\d?\b`), "AAC"},
	{regexp.MustCompile(`(?i)\bflac\b`), "FLAC"},
	{regexp.MustCompile(`(?i)\bopus\b`), "Opus"},
	{regexp.MustCompile(`(?i)\bmp3\b`), "MP3"},
	{regexp.MustCompile(`(?i)\bpcm|lpcm\b`), "PCM"},
}

var reAtmos = regexp.MustCompile(`(?i)\batmos\b`)

var reChannels = regexp.MustCompile(`(?i)(?:\b|[a-z+])([1-9])[\s.]([01])(?:\b|ch)`)

// Audio returns the audio codec of a release with its channels and Atmos when named:
// "DD+ 5.1 Atmos", "DTS-HD MA 7.1", "AAC 2.0". Atmos alone counts as DD+ (streaming
// releases). "" if nothing is said.
func Audio(t string) string {
	a := ""
	for _, w := range audioWords {
		if w.re.MatchString(t) {
			a = w.audio
			break
		}
	}
	atmos := reAtmos.MatchString(t)
	if a == "" && atmos {
		a = "DD+"
	}
	if a == "" {
		return ""
	}
	if m := reChannels.FindStringSubmatch(t); m != nil {
		a += " " + m[1] + "." + m[2]
	}
	if atmos && (strings.HasPrefix(a, "DD+") || strings.HasPrefix(a, "TrueHD")) {
		a += " Atmos"
	}
	return a
}

var subWords = []struct {
	re   *regexp.Regexp
	subs string
}{
	{regexp.MustCompile(`(?i)\b(?:multi[\s.-]?subs?|msubs?|multisub)\b`), "multi"},
	{regexp.MustCompile(`(?i)\b(?:vose|v\.o\.s\.e|subs?[\s.-]?(?:esp|spa|es|español|espanol|castellano|spanish)|subtitulad[oa]s?|subt[ií]tulos?[\s.-]?(?:en[\s.-])?(?:español|espanol|castellano)?)\b`), "es"},
	{regexp.MustCompile(`(?i)\b(?:vostfr|subfrench|stfr)\b`), "fr"},
	{regexp.MustCompile(`(?i)\b(?:esubs?|subs?[\s.-]?(?:eng|en|english))\b`), "en"},
	{regexp.MustCompile(`(?i)\b(?:subs?|subbed|hardsubs?|softsubs?|subtitles?|vostf?)\b`), "yes"},
}

// Subtitles returns the language of the subtitles a release announces ("multi", a code,
// "yes" when the language is not said, "" when none are named).
func Subtitles(t string) string {
	for _, w := range subWords {
		if w.re.MatchString(t) {
			return w.subs
		}
	}
	return ""
}

// withoutSubs blanks the subtitle words of a title.
func withoutSubs(t string) string {
	for _, w := range subWords {
		t = w.re.ReplaceAllString(t, " ")
	}
	return t
}

// Group returns the release group after the last dash ("" if none).
func Group(raw string) string {
	t := strings.TrimSpace(reExt.ReplaceAllString(raw, ""))
	if strings.HasPrefix(t, "[") { // anime: [Group] Title
		if i := strings.Index(t, "]"); i > 1 {
			return t[1:i]
		}
	}
	m := reGroup.FindStringSubmatch(t)
	if m == nil {
		return ""
	}
	g := strings.Trim(m[1], ".")
	if _, err := strconv.Atoi(g); err == nil || Resolution(g) > 0 || strings.ContainsAny(g, " ") || len(g) > 20 {
		return ""
	}
	return g
}

// Proper reports PROPER/REPACK/RERIP releases.
func Proper(t string) bool { return reProper.MatchString(t) }

// Common fills the fields shared by every kind.
func Common(raw string, p *core.Parsed) {
	c := Clean(raw)
	p.Codec = Codec(c)
	p.Audio = Audio(c)
	p.Subs = Subtitles(c)
	p.Lang = Language(withoutSubs(c)) // "Sub Esp" names the subtitles, not the audio

	p.Group = Group(raw)
	p.Proper = Proper(c)
}

// titleBefore cuts the cleaned title at index i and tidies it.
func titleBefore(c string, i int) string {
	t := reBrackets.ReplaceAllString(c[:i], " ")
	t = reAKA.ReplaceAllString(t, "")
	return strings.TrimSpace(strings.Trim(reSpaces.ReplaceAllString(t, " "), " -(["))
}

// Movie parses a movie release: "Dune.Part.Two.2024.1080p.WEB-DL.H.264-FLUX".
func Movie(raw string) (core.Parsed, bool) {
	p, _, ok := Rules().parseMovie(raw)
	return p, ok
}

// TV parses an episode or season release:
// "Show.Name.S01E02.1080p.WEB", "Show S01E01E02", "Show 1x02", "Show S02 Complete",
// "Show 2024.01.15 720p" (daily), "[Group] Show - 05 [1080p]" (anime), "Serie [Cap.102]".
func TV(raw string) (core.Parsed, bool) {
	p, _, ok := Rules().parseTV(raw, false)
	return p, ok
}

// TVPath parses a video file inside a download or library folder. It succeeds when the
// file name has episode marks; when it lacks the season or the title, the nearest parent
// folders supply them (the title may stay empty):
// "Show (2019)/Season 2/05 - Title.mkv", "Show.S01.1080p/E05.mkv".
func TVPath(path string) (core.Parsed, bool) {
	rs := Rules()
	var parts []string
	for _, s := range strings.Split(filepath.ToSlash(path), "/") {
		if s != "" {
			parts = append(parts, s)
		}
	}
	if len(parts) == 0 {
		return core.Parsed{Kind: core.KindTV}, false
	}
	p, info, ok := rs.parseTV(parts[len(parts)-1], true)
	if !ok {
		return p, false
	}
	needSeason := !info.seasonKnown && p.Absolute == 0 && p.AirDate == ""
	for i := len(parts) - 2; i >= 0 && i >= len(parts)-4 && (needSeason || p.Title == ""); i-- {
		fp, finfo, fok := rs.parseTV(parts[i], true)
		if fok {
			if needSeason && finfo.seasonKnown {
				p.Season, needSeason = fp.Season, false
			}
			if p.Title == "" && fp.Title != "" {
				p.Title, p.Year = fp.Title, fp.Year
			}
			continue
		}
		if p.Title == "" { // "Show Name (2019)": a folder named after the series
			if mp, _, ok := rs.parseMovie(parts[i]); ok {
				p.Title, p.Year = mp.Title, mp.Year
			} else {
				p.Title = Clean(parts[i])
			}
		}
	}
	return p, true
}

// tvInfo is what parseTV knows beyond core.Parsed.
type tvInfo struct {
	rule        string
	seasonKnown bool
	subGroup    string // [group] captured by a Sonarr anime rule
}

// parseTV reads an episode or season release with the Sonarr port and with arrgo's rules
// (Spanish trackers, Telegram uploads, files inside folders). Sonarr's reading wins,
// except when arrgo's names the season explicitly and Sonarr only found an absolute
// number or a season pack: Sonarr reads "Show S2 - 05" as absolute 5 and "Temporada 1
// Capitulo 3" as season 1, then fixes them with scene mappings arrgo does not have. A
// Sonarr result without a series title ("S01E05.mkv") is left to arrgo's rules, which
// may find the title elsewhere.
func (rs *RuleSet) parseTV(raw string, path bool) (core.Parsed, tvInfo, bool) {
	raw = prepare(raw)
	ap, ainfo, aok := rs.parseTVArrgo(raw, path)
	sp, rule, sok := rs.sonarrTV(raw)
	if sok && sp.Title == "" && !path {
		sok = false
	}
	sinfo := tvInfo{rule: rule.rule, seasonKnown: sp.Season > 0, subGroup: rule.subGroup}
	p, info, ok := sp, sinfo, true
	switch {
	case !sok:
		p, info, ok = ap, ainfo, aok
	case !aok:
	case path:
		p, info = ap, ainfo // arrgo reads folders; Sonarr only the file name
	case episodic(ap) && ainfo.seasonKnown &&
		(sp.Absolute > 0 && len(sp.Episodes) == 0 || sp.FullSeason && len(ap.Episodes) == 1):
		p, info = ap, ainfo
	}
	if ok {
		enrichTV(raw, &p, info.subGroup)
		splitAltTitle(&p)
	}
	return p, info, ok
}

// episodic reports a reading with a season and episode numbers.
func episodic(p core.Parsed) bool { return p.Season > 0 && len(p.Episodes) > 0 }

// parseTVArrgo reads a release with arrgo's own tv rules.
func (rs *RuleSet) parseTVArrgo(raw string, path bool) (core.Parsed, tvInfo, bool) {
	raw = rs.applyClean(stripExt(raw))
	c := Clean(raw)
	for _, r := range rs.tv {
		m := r.re.FindStringSubmatchIndex(c)
		if m == nil {
			continue
		}
		p, info, ok := tvMatch(r, c, m)
		if !ok || p.Title == "" && !path {
			continue
		}
		p.Quality = VideoQuality(c)
		_, fansub := r.index["group"]
		if (fansub || p.Absolute > 0) && !HasSource(c) {
			// Fansub releases rarely name their source: they are web rips.
			p.Quality = "WEBDL-" + strconv.Itoa(max(Resolution(c), 720)) + "p"
		}
		Common(raw, &p)
		if g := r.get(c, m, "group"); g != "" {
			p.Group = strings.TrimSpace(g)
		}
		return p, info, true
	}
	return core.Parsed{Kind: core.KindTV}, tvInfo{}, false
}

// tvMatch turns the groups of one match into a parsed episode, season or pack.
func tvMatch(r compiled, c string, m []int) (core.Parsed, tvInfo, bool) {
	p := core.Parsed{Kind: core.KindTV}
	info := tvInfo{rule: r.Name}
	addRange := func(from, to int) {
		if to > from && to <= from+50 {
			for e := from + 1; e <= to; e++ {
				p.Episodes = append(p.Episodes, e)
			}
		}
	}
	if v, ok := r.num(c, m, "code"); ok {
		p.Season, p.Episode, info.seasonKnown = v/100, v%100, true
		p.Episodes = []int{p.Episode}
		if e, ok := r.num(c, m, "code_end"); ok && e/100 == p.Season {
			addRange(p.Episode, e%100)
		}
	}
	if v, ok := r.num(c, m, "season"); ok {
		p.Season, info.seasonKnown = v, true
	}
	if v, ok := r.num(c, m, "episode"); ok {
		p.Episode, p.Episodes = v, []int{v}
		if e, ok := r.num(c, m, "episode_end"); ok {
			addRange(v, e)
		}
		last := v
		for _, mm := range reMultiEp.FindAllStringSubmatch(r.get(c, m, "more"), -1) {
			n, _ := strconv.Atoi(mm[1])
			if n <= last || n > last+50 {
				continue
			}
			// "E01-E03" means a range, "E01E02E03" a list: both end up as 1, 2, 3.
			addRange(last, n)
			last = n
		}
	}
	if v, ok := r.num(c, m, "absolute"); ok {
		if v >= 1900 && v <= 2099 {
			return p, info, false // a year, not an episode
		}
		p.Absolute = v
	}
	if y, ok := r.num(c, m, "air_year"); ok {
		mo, _ := r.num(c, m, "air_month")
		d, _ := r.num(c, m, "air_day")
		if mo < 1 || mo > 12 || d < 1 || d > 31 {
			return p, info, false
		}
		p.AirDate = fmt.Sprintf("%04d-%02d-%02d", y, mo, d)
	}
	if len(p.Episodes) == 0 && p.Absolute == 0 && p.AirDate == "" {
		if !info.seasonKnown {
			return p, info, false
		}
		p.FullSeason = true
	}
	if !info.seasonKnown && len(p.Episodes) > 0 {
		p.Season = 1 // "Part 2 of 6", "Episode 5": mini-series and single-season shows
	}
	if t := r.get(c, m, "title"); t != "" {
		p.Title = tidyTitle(t)
	} else {
		p.Title = titleBefore(c, m[0])
	}
	if y, ok := r.num(c, m, "year"); ok {
		p.Year = y
	}
	// "Show (2019) S01E01": keep the year apart from the title.
	if m := reYear.FindStringSubmatchIndex(" " + p.Title + " "); m != nil && m[2]-1 > 0 {
		p.Year, _ = strconv.Atoi(p.Title[m[2]-1 : m[3]-1])
		p.Title = strings.TrimSpace(strings.Trim(p.Title[:m[2]-1], " ("))
	}
	return p, info, true
}

// parseMovie reads a movie release: the Radarr port first, then arrgo's rules.
func (rs *RuleSet) parseMovie(raw string) (core.Parsed, string, bool) {
	raw = prepare(raw)
	p, rule, ok := rs.radarrMovie(raw)
	if !ok {
		p, rule, ok = rs.parseMovieArrgo(raw)
	}
	if ok {
		group := p.Group
		enrich(raw, &p, true)
		if validGroup(group) {
			p.Group = group // the group the title rule captured
		}
		splitAltTitle(&p)
	}
	return p, rule, ok
}

// parseMovieArrgo reads a movie release with arrgo's own movie rules.
func (rs *RuleSet) parseMovieArrgo(raw string) (core.Parsed, string, bool) {
	raw = rs.applyClean(stripExt(raw))
	c := Clean(raw)
	// Open brackets so years and tags inside them count: "Dune (2021) [1080p]".
	c = reBrackets.ReplaceAllStringFunc(c, func(s string) string { return " " + strings.Trim(s, "[]{}") + " " })
	c = strings.TrimSpace(reSpaces.ReplaceAllString(strings.NewReplacer("(", " ", ")", " ").Replace(c), " "))
	for _, r := range rs.movie {
		m := r.re.FindStringSubmatchIndex(c)
		if m == nil {
			continue
		}
		p := core.Parsed{Kind: core.KindMovie}
		if t := r.get(c, m, "title"); t != "" {
			p.Title = tidyTitle(t)
		} else {
			p.Title = titleBefore(c, m[0])
		}
		p.Year, _ = r.num(c, m, "year")
		// "Dune 4K 2021": quality words before the year are not part of the title.
		if loc := reTag.FindStringIndex(p.Title); loc != nil && loc[0] > 0 {
			p.Title = strings.TrimSpace(p.Title[:loc[0]])
		}
		if p.Title == "" {
			continue
		}
		p.Quality = VideoQuality(c)
		Common(raw, &p)
		if g := r.get(c, m, "group"); g != "" {
			p.Group = strings.TrimSpace(g)
		}
		return p, r.Name, true
	}
	return core.Parsed{Kind: core.KindMovie}, "", false
}

var reTag = regexp.MustCompile(`(?i)\b(2160p|1080p|1080i|720p|576p|480p|4k|uhd|web-?dl|webrip|bluray|blu-ray|bdrip|brrip|hdtv|dvdrip|remux|x264|x265|h264|h265|hevc|hdcam)\b`)

var reAKA = regexp.MustCompile(`(?i)\s+(?:aka|a k a)\s+.*$`)

// tidyTitle cleans a captured title: separators, brackets, "AKA other title".
func tidyTitle(t string) string {
	t = reBrackets.ReplaceAllString(Clean(t), "")
	t = reAKA.ReplaceAllString(t, "")
	return strings.TrimSpace(strings.Trim(reSpaces.ReplaceAllString(t, " "), " -(["))
}

var (
	reHiRes = regexp.MustCompile(`24[\s-]?bit|hi[\s-]?res|24-(44|48|88|96|176|192)`)
	reV0    = regexp.MustCompile(`\bv0\b`)
	reV2    = regexp.MustCompile(`\bv2\b`)
)

// MusicQuality maps a title to a quality of quality.MusicScale ("" if unknown).
func MusicQuality(t string) string {
	l := strings.ToLower(t)
	hasFLAC := strings.Contains(l, "flac") || strings.Contains(l, "lossless") || strings.Contains(l, "alac")
	switch {
	case hasFLAC && (reHiRes.MatchString(l)):
		return "FLAC-24bit"
	case hasFLAC:
		return "FLAC"
	case strings.Contains(l, "320") || reV0.MatchString(l):
		return "MP3-320"
	case strings.Contains(l, "mp3") || strings.Contains(l, "192") || strings.Contains(l, "256") || reV2.MatchString(l):
		return "MP3-192"
	}
	return ""
}

// Music parses an album release: "Artist - Album (2020) [FLAC 24bit]" or "Artist-Album-2020-FLAC-GRP".
func Music(raw string) (core.Parsed, bool) {
	p := core.Parsed{Kind: core.KindMusic}
	t := strings.TrimSpace(reExt.ReplaceAllString(raw, ""))
	p.Quality = MusicQuality(t)
	// Normalise scene style: "Artist-Album-2020-FLAC-GRP" → spaced dashes.
	if !strings.Contains(t, " ") {
		t = strings.ReplaceAll(t, "_", " ")
		if strings.Count(t, "-") >= 2 && !strings.Contains(t, " - ") {
			parts := strings.Split(t, "-")
			t = strings.Join(parts, " - ")
		}
	}
	t = strings.ReplaceAll(t, ".", " ")
	parts := strings.SplitN(t, " - ", 2)
	if len(parts) < 2 {
		return p, false
	}
	p.Artist = strings.TrimSpace(parts[0])
	rest := parts[1]
	if loc := reBookYear.FindStringSubmatchIndex(rest); loc != nil {
		p.Year, _ = strconv.Atoi(rest[loc[2]:loc[3]])
		rest = rest[:loc[0]]
	} else if loc := reYear.FindStringSubmatchIndex(rest); loc != nil {
		p.Year, _ = strconv.Atoi(rest[loc[2]:loc[3]])
		rest = rest[:loc[2]]
	}
	if i := reMusicBits.FindStringIndex(rest); i != nil {
		rest = rest[:i[0]]
	}
	rest = reBrackets.ReplaceAllString(rest, "")
	if i := strings.Index(rest, " - "); i > 0 {
		rest = rest[:i]
	}
	p.Title = strings.TrimSpace(strings.Trim(strings.TrimSpace(rest), "-([ "))
	if p.Artist == "" || p.Title == "" {
		return p, false
	}
	p.Group = Group(raw)
	return p, true
}

var reBookFmt = regexp.MustCompile(`(?i)\b(epub|azw3|mobi|pdf)\b`)

// BookQuality returns the best format named in a title (epub > azw3 > mobi > pdf).
func BookQuality(t string) string {
	best := ""
	rank := map[string]int{"pdf": 1, "mobi": 2, "azw3": 3, "epub": 4}
	for _, m := range reBookFmt.FindAllString(strings.ToLower(t)+" "+strings.ToLower(filepath.Ext(t)), -1) {
		m = strings.ToLower(strings.Trim(m, ". "))
		if rank[m] > rank[best] {
			best = m
		}
	}
	return best
}

// Book parses a book release: "Author - Title (2019) [epub]" or "Author - Title.epub".
func Book(raw string) (core.Parsed, bool) {
	p := core.Parsed{Kind: core.KindBook}
	p.Quality = BookQuality(raw)
	t := strings.TrimSpace(reExt.ReplaceAllString(raw, ""))
	t = strings.ReplaceAll(t, "_", " ")
	if !strings.Contains(t, " ") {
		t = strings.ReplaceAll(t, ".", " ")
	}
	parts := strings.SplitN(t, " - ", 2)
	if len(parts) < 2 {
		return p, false
	}
	p.Author = strings.TrimSpace(parts[0])
	rest := parts[1]
	if loc := reBookYear.FindStringSubmatchIndex(rest); loc != nil {
		p.Year, _ = strconv.Atoi(rest[loc[2]:loc[3]])
		rest = rest[:loc[0]]
	} else if loc := reYear.FindStringSubmatchIndex(rest); loc != nil {
		p.Year, _ = strconv.Atoi(rest[loc[2]:loc[3]])
		rest = rest[:loc[2]]
	}
	rest = reBrackets.ReplaceAllString(rest, "")
	rest = reBookFmt.ReplaceAllString(rest, "")
	p.Title = strings.TrimSpace(strings.Trim(strings.TrimSpace(rest), "-([ "))
	if p.Author == "" || p.Title == "" {
		return p, false
	}
	return p, true
}

// Guess parses a title without knowing its kind, using the category hint when present
// (Newznab/Torznab categories: 2000 movies, 5000 TV, 3000 audio, 7000 books, 1000 consoles
// and 4050 PC games).
func Guess(raw string, category int) (core.Parsed, bool) {
	switch {
	case category >= 2000 && category < 3000:
		if p, ok := Movie(raw); ok {
			return p, true
		}
		return bareTitle(raw)
	case category >= 5000 && category < 6000:
		if p, ok := TV(raw); ok {
			return p, true
		}
		if p, ok := Movie(raw); ok {
			return p, true
		}
		if p, ok := bareTitle(raw); ok {
			p.Kind = core.KindTV
			return p, true
		}
		return core.Parsed{}, false
	case category >= 3000 && category < 4000:
		return Music(raw)
	case category >= 7000 && category < 8000:
		return Book(raw)
	case category >= 1000 && category < 2000, category == 4000, category == 4050:
		return GameIn(raw, category)
	}
	if p, ok := TV(raw); ok {
		return p, true
	}
	if p, ok := Movie(raw); ok && p.Quality != "" {
		return p, true
	}
	if q := MusicQuality(raw); q != "" {
		if p, ok := Music(raw); ok {
			return p, true
		}
	}
	if BookQuality(raw) != "" {
		if p, ok := Book(raw); ok {
			return p, true
		}
	}
	if p, ok := Movie(raw); ok {
		return p, true
	}
	return bareTitle(raw) // only a title: "El Arca", "Amsterdamned II"
}
