// Package parse extracts structured data from release titles: title, year, season/episode,
// quality, codec, language, group. The logic follows the ideas of Sonarr/Radarr's parsers
// (read, not copied) in a much smaller form.
package parse

import (
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/macklus/arrgo/internal/core"
)

// Version is stored with every indexed item; bump it when parsing changes so the
// index is re-parsed on start-up.
const Version = 3

var (
	reSep      = regexp.MustCompile(`[._]+`)
	reSpaces   = regexp.MustCompile(`\s+`)
	reYear     = regexp.MustCompile(`\b((?:19|20)\d{2})\b`)
	reRes      = regexp.MustCompile(`(?i)\b(2160p|4k|uhd|1080p|1080i|720p|576p|480p|360p)\b`)
	reGroup    = regexp.MustCompile(`-\s?([A-Za-z0-9][A-Za-z0-9.]*?)(?:\[[^\]]*\])?(?:\.(?:mkv|mp4|avi|m4v|ts|torrent|nzb))?$`)
	reProper   = regexp.MustCompile(`(?i)\b(proper|repack|rerip|real)\b`)
	reBrackets = regexp.MustCompile(`\[[^\]]*\]|\{[^}]*\}`)
	reExt      = regexp.MustCompile(`(?i)\.(mkv|mp4|avi|m4v|ts|wmv|torrent|nzb|flac|mp3|m4a|epub|mobi|azw3|pdf)$`)

	// TV
	reSxxEyy    = regexp.MustCompile(`(?i)\bS(\d{1,2})[\s.]?E(\d{1,4})((?:[\s.-]?E?\d{1,4})*)\b`)
	reNxNN      = regexp.MustCompile(`(?i)\b(\d{1,2})x(\d{2,3})\b`)
	reSeason    = regexp.MustCompile(`(?i)\b(?:S(\d{1,2})|Season[\s.]?(\d{1,2}))\b`)
	reDaily     = regexp.MustCompile(`\b((?:19|20)\d{2})[\s.-](\d{2})[\s.-](\d{2})\b`)
	reAnime     = regexp.MustCompile(`^\[([^\]]+)\]\s*(.+?)\s+-\s+(\d{1,4})(?:v\d)?\s*(?:[\[(].*)?$`)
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
	if Resolution(g) > 0 || strings.ContainsAny(g, " ") || len(g) > 20 {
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
	p.Lang = Language(c)
	p.Group = Group(raw)
	p.Proper = Proper(c)
}

// titleBefore cuts the cleaned title at index i and tidies it.
func titleBefore(c string, i int) string {
	t := strings.TrimSpace(c[:i])
	t = strings.Trim(t, " -([")
	t = reBrackets.ReplaceAllString(t, "")
	return strings.TrimSpace(reSpaces.ReplaceAllString(t, " "))
}

// Movie parses a movie release: "Dune.Part.Two.2024.1080p.WEB-DL.H.264-FLUX".
func Movie(raw string) (core.Parsed, bool) {
	p := core.Parsed{Kind: core.KindMovie}
	c := Clean(raw)
	// Open brackets so years and tags inside them count: "Dune (2021) [1080p]".
	c = reBrackets.ReplaceAllStringFunc(c, func(s string) string { return " " + strings.Trim(s, "[]{}") + " " })
	c = strings.TrimSpace(reSpaces.ReplaceAllString(c, " "))
	locs := reYear.FindAllStringSubmatchIndex(c, -1)
	if len(locs) == 0 {
		// No year: cut at the first quality word.
		i := firstTagIndex(c)
		if i <= 0 {
			return p, false
		}
		p.Title = titleBefore(c, i)
	} else {
		// The last year that is not the first word is the release year
		// ("2001 A Space Odyssey 1968", "Blade Runner 2049 2017").
		loc := locs[len(locs)-1]
		if loc[2] == 0 {
			return p, false
		}
		p.Year, _ = strconv.Atoi(c[loc[2]:loc[3]])
		p.Title = titleBefore(c, loc[2])
	}
	if p.Title == "" {
		return p, false
	}
	p.Quality = VideoQuality(c)
	Common(raw, &p)
	return p, true
}

var reTag = regexp.MustCompile(`(?i)\b(2160p|1080p|1080i|720p|576p|480p|4k|uhd|web-?dl|webrip|web|bluray|blu-ray|bdrip|brrip|hdtv|dvdrip|remux|x264|x265|h264|h265|hevc|proper|repack|multi|cam|hdcam|ts)\b`)

func firstTagIndex(c string) int {
	loc := reTag.FindStringIndex(c)
	if loc == nil {
		return -1
	}
	return loc[0]
}

// TV parses an episode or season release:
// "Show.Name.S01E02.1080p.WEB", "Show S01E01E02", "Show 1x02", "Show S02 Complete",
// "Show 2024.01.15 720p" (daily), "[Group] Show - 05 [1080p]" (anime).
func TV(raw string) (core.Parsed, bool) {
	p := core.Parsed{Kind: core.KindTV}
	if m := reAnime.FindStringSubmatch(strings.TrimSpace(reExt.ReplaceAllString(raw, ""))); m != nil {
		p.Title = Clean(m[2])
		p.Absolute, _ = strconv.Atoi(m[3])
		// Fansub releases rarely name their source: they are web rips.
		p.Quality = VideoQuality(Clean(raw))
		if !HasSource(Clean(raw)) {
			p.Quality = "WEBDL-" + strconv.Itoa(max(Resolution(raw), 720)) + "p"
		}
		Common(raw, &p)
		p.Group = m[1]
		return p, true
	}
	c := Clean(raw)
	switch {
	case reSxxEyy.MatchString(c):
		loc := reSxxEyy.FindStringSubmatchIndex(c)
		p.Season, _ = strconv.Atoi(c[loc[2]:loc[3]])
		p.Episode, _ = strconv.Atoi(c[loc[4]:loc[5]])
		p.Episodes = []int{p.Episode}
		if loc[6] >= 0 && loc[7] > loc[6] {
			last := p.Episode
			for _, m := range reMultiEp.FindAllStringSubmatch(c[loc[6]:loc[7]], -1) {
				n, _ := strconv.Atoi(m[1])
				if n <= last || n > last+50 {
					continue
				}
				// "E01-E03" means a range.
				for e := last + 1; e <= n; e++ {
					p.Episodes = append(p.Episodes, e)
				}
				last = n
			}
		}
		p.Title = titleBefore(c, loc[0])
	case reNxNN.MatchString(c):
		loc := reNxNN.FindStringSubmatchIndex(c)
		p.Season, _ = strconv.Atoi(c[loc[2]:loc[3]])
		p.Episode, _ = strconv.Atoi(c[loc[4]:loc[5]])
		p.Episodes = []int{p.Episode}
		p.Title = titleBefore(c, loc[0])
	case reDaily.MatchString(c):
		loc := reDaily.FindStringSubmatchIndex(c)
		p.AirDate = c[loc[2]:loc[3]] + "-" + c[loc[4]:loc[5]] + "-" + c[loc[6]:loc[7]]
		p.Title = titleBefore(c, loc[0])
	case reSeason.MatchString(c):
		loc := reSeason.FindStringSubmatchIndex(c)
		if loc[2] >= 0 {
			p.Season, _ = strconv.Atoi(c[loc[2]:loc[3]])
		} else {
			p.Season, _ = strconv.Atoi(c[loc[4]:loc[5]])
		}
		p.FullSeason = true
		p.Title = titleBefore(c, loc[0])
	default:
		return p, false
	}
	// "Show (2019) S01E01": keep the year apart from the title.
	if m := reYear.FindStringSubmatchIndex(" " + p.Title + " "); m != nil && m[2]-1 > 0 {
		p.Year, _ = strconv.Atoi(p.Title[m[2]-1 : m[3]-1])
		p.Title = strings.TrimSpace(strings.Trim(p.Title[:m[2]-1], " ("))
	}
	if p.Title == "" {
		return p, false
	}
	p.Quality = VideoQuality(c)
	Common(raw, &p)
	return p, true
}

// MusicQuality maps a title to a quality of quality.MusicScale ("" if unknown).
func MusicQuality(t string) string {
	l := strings.ToLower(t)
	hasFLAC := strings.Contains(l, "flac") || strings.Contains(l, "lossless") || strings.Contains(l, "alac")
	switch {
	case hasFLAC && (regexp.MustCompile(`24[\s-]?bit|hi[\s-]?res|24-(44|48|88|96|176|192)`).MatchString(l)):
		return "FLAC-24bit"
	case hasFLAC:
		return "FLAC"
	case strings.Contains(l, "320") || regexp.MustCompile(`\bv0\b`).MatchString(l):
		return "MP3-320"
	case strings.Contains(l, "mp3") || strings.Contains(l, "192") || strings.Contains(l, "256") || regexp.MustCompile(`\bv2\b`).MatchString(l):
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
	if loc := reYear.FindStringSubmatchIndex(rest); loc != nil {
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
	if loc := reYear.FindStringSubmatchIndex(rest); loc != nil {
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
// (Newznab/Torznab categories: 2000 movies, 5000 TV, 3000 audio, 7000 books).
func Guess(raw string, category int) (core.Parsed, bool) {
	switch {
	case category >= 2000 && category < 3000:
		return Movie(raw)
	case category >= 5000 && category < 6000:
		if p, ok := TV(raw); ok {
			return p, true
		}
		return Movie(raw)
	case category >= 3000 && category < 4000:
		return Music(raw)
	case category >= 7000 && category < 8000:
		return Book(raw)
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
	return Movie(raw)
}
