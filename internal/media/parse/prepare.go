package parse

import (
	"regexp"
	"strings"

	"github.com/macklus/arrgo/internal/core"
)

// Release names as Spanish and Latin trackers and Telegram channels post them break the
// Sonarr/Radarr patterns in a few ways; prepare puts them in the shape those patterns read,
// and the title is tidied after.
var (
	// A name with no separators at all: "ElCastillo1x64KUHD".
	reSquashed = regexp.MustCompile(`^[\p{L}\p{N}]{6,}$`)
	reCamel    = regexp.MustCompile(`(\p{Ll})(\p{Lu})`)
	// Season x episode glued to a resolution: "1x64K" = 1x6 4K, "2x101080p" = 2x10 1080p.
	reGluedEp = regexp.MustCompile(`(?i)(\p{L})?(\d{1,2})x(\d{1,3}?)(4k|uhd|2160p|1080p|720p|480p)`)
	reGluedQ  = regexp.MustCompile(`(?i)(4k)(uhd|hdr|dv)`)
	// The year last, after the quality tags: "En directo Web-dl 4K DV HDR (2026)".
	reTrailingYear = regexp.MustCompile(`\s*[(\[]\s*((?:19|20)\d{2})\s*[)\]]\s*$`)
	reQualityTag   = regexp.MustCompile(`(?i)(?:^|[\s.\[(_-])(web-?dl|web-?rip|webrip|web|hdtv|blu-?ray|bdrip|brrip|bdremux|remux|dvdrip|hdrip|microhd|4k|uhd|2160p|1080p|720p|480p|hdr10\+?|hdr|dv|dolby[\s.]?vision|x26[45]|h\.?26[45]|hevc|xvid)(?:$|[\s.\])_-])`)
	// An uploader's signature: "Pioneras.by xusman", "Title [by Someone]".
	reBySignature = regexp.MustCompile(`(?i)(?:\.by[\s._]+\S+|\s*[\[(]by\s+[^\])]+[\])])\s*$`)
	// An alternative title in brackets or after a slash: "Animales (Animals)", "El arca / The Ark".
	reParenAlt = regexp.MustCompile(`^(.+?)\s*\(\s*([^()]*\p{L}[^()]*)\s*\)\s*$`)
	reSlashAlt = regexp.MustCompile(`^(.+?)\s+/\s+(.+)$`)
)

// prepare fixes what the patterns cannot read: squashed names, the year after the quality tags
// and uploaders' signatures. Paths (with "/") are left as they are.
func prepare(raw string) string {
	if strings.Contains(raw, "/") {
		return raw
	}
	s := strings.TrimSpace(raw)
	if reSquashed.MatchString(s) {
		s = reCamel.ReplaceAllString(s, "$1 $2")
		s = reGluedEp.ReplaceAllString(s, "$1 ${2}x$3 $4")
		s = reGluedQ.ReplaceAllString(s, "$1 $2")
		s = strings.Join(strings.Fields(s), " ")
	}
	s = reBySignature.ReplaceAllString(s, "")
	if m := reTrailingYear.FindStringSubmatchIndex(s); m != nil {
		head := s[:m[0]]
		if q := reQualityTag.FindStringIndex(head); q != nil && q[0] > 0 {
			year := s[m[2]:m[3]]
			s = strings.TrimSpace(head[:q[0]]) + " (" + year + ") " + strings.TrimSpace(head[q[0]:])
		}
	}
	return s
}

// splitAltTitle moves an alternative title out of the title: "Animales (Animals)" is the
// title "Animales", also known as "Animals"; "El arca / The Ark" too.
func splitAltTitle(p *core.Parsed) {
	t := strings.TrimSpace(p.Title)
	for _, re := range []*regexp.Regexp{reParenAlt, reSlashAlt} {
		if m := re.FindStringSubmatch(t); m != nil && !reYear.MatchString(m[2]) {
			main, alt := strings.TrimSpace(m[1]), strings.Trim(strings.TrimSpace(m[2]), "-")
			if main != "" && alt != "" {
				p.Title = main
				p.AltTitles = append(p.AltTitles, alt)
				return
			}
		}
	}
}

// reBareTitle is a name with nothing but words: no year, no episode, no tags.
var reBareTitle = regexp.MustCompile(`^[\p{L}\p{N}][\p{L}\p{N}\s'’:,&!¡¿?.-]*$`)

// bareTitle reads a name that is only a title ("El Arca", "Amsterdamned II"), as channels
// post them: a movie guess, which identification also looks up as a series.
func bareTitle(raw string) (core.Parsed, bool) {
	c := Clean(prepare(raw))
	if c == "" || !reBareTitle.MatchString(c) || len(strings.Fields(c)) > 10 || len([]rune(c)) < 2 {
		return core.Parsed{}, false
	}
	p := core.Parsed{Kind: core.KindMovie, Title: c}
	Common(raw, &p)
	p.Group = ""
	splitAltTitle(&p)
	return p, true
}
