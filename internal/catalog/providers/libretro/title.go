package libretro

import (
	"fmt"
	"hash/fnv"
	"regexp"
	"strings"

	"github.com/macklus/arrgo/internal/kit/textnorm"
)

// tagRE matches a parenthesised or bracketed tag of a No-Intro / Redump name.
var tagRE = regexp.MustCompile(`\s*(\([^()]*\)|\[[^\[\]]*\])`)

// sepRE splits a title into its segments ("Legend of Zelda, The - A Link to the Past").
var sepRE = regexp.MustCompile(`\s+-\s+|:\s+`)

// articleRE matches a segment whose article was moved to the end ("Legend of Zelda, The").
var articleRE = regexp.MustCompile(`^(.+), (The|A|An|Die|Der|Das|Le|La|Les|L'|El|Los|Las|Il|Lo|Gli|De|Het|Een|Ein|Eine|Un|Une)$`)

// BaseTitle returns a No-Intro / Redump / libretro name without its tags and with trailing
// articles moved to the front: "Super Mario World (Europe) (Rev 1)" → "Super Mario World",
// "Legend of Zelda, The - A Link to the Past (USA)" → "The Legend of Zelda - A Link to the Past",
// "Final Fantasy VII (USA) (Disc 1)" → "Final Fantasy VII".
func BaseTitle(noIntroName string) string {
	s := tagRE.ReplaceAllString(noIntroName, "")
	s = strings.Join(strings.Fields(s), " ")
	if s == "" {
		return strings.TrimSpace(noIntroName)
	}
	seps := sepRE.FindAllStringIndex(s, -1)
	var b strings.Builder
	prev := 0
	for _, loc := range seps {
		b.WriteString(fixArticle(s[prev:loc[0]]))
		b.WriteString(s[loc[0]:loc[1]])
		prev = loc[1]
	}
	b.WriteString(fixArticle(s[prev:]))
	return b.String()
}

func fixArticle(seg string) string {
	m := articleRE.FindStringSubmatch(seg)
	if m == nil {
		return seg
	}
	if m[2] == "L'" {
		return "L'" + m[1]
	}
	return m[2] + " " + m[1]
}

// tags returns the contents of the parenthesised and bracketed tags of a name.
func tags(name string) []string {
	var out []string
	for _, m := range tagRE.FindAllString(name, -1) {
		m = strings.TrimSpace(m)
		out = append(out, m[1:len(m)-1])
	}
	return out
}

// unwantedWords mark variants that are not the retail game: they are dropped when the title
// has a retail variant.
var unwantedWords = map[string]bool{"demo": true, "beta": true, "proto": true, "prototype": true,
	"sample": true, "program": true, "pirate": true, "bootleg": true, "hack": true, "debug": true,
	"kiosk": true}

// isBIOS reports a BIOS or system entry, which is never a game.
func isBIOS(name string) bool {
	if strings.HasPrefix(name, "[BIOS]") {
		return true
	}
	for _, t := range tags(name) {
		if strings.EqualFold(t, "BIOS") {
			return true
		}
	}
	return false
}

// isUnwanted reports a demo, beta, prototype, sample, program, pirate, bootleg or hack.
func isUnwanted(name string) bool {
	for _, t := range tags(name) {
		for _, w := range strings.FieldsFunc(strings.ToLower(t), func(r rune) bool {
			return r == ' ' || r == ',' || r == '-'
		}) {
			if unwantedWords[w] {
				return true
			}
		}
	}
	return false
}

// knownRegions are the region names No-Intro and Redump use in tags.
var knownRegions = map[string]bool{"World": true, "USA": true, "Europe": true, "Japan": true,
	"Asia": true, "Australia": true, "Brazil": true, "Canada": true, "China": true, "France": true,
	"Germany": true, "Hong Kong": true, "Italy": true, "Korea": true, "Netherlands": true,
	"Spain": true, "Sweden": true, "Taiwan": true, "UK": true, "Russia": true, "Scandinavia": true,
	"Latin America": true, "Denmark": true, "Finland": true, "Norway": true, "Poland": true,
	"Portugal": true, "Greece": true, "Mexico": true, "Argentina": true, "India": true,
	"Belgium": true, "Austria": true, "Switzerland": true, "New Zealand": true, "Ireland": true,
	"Israel": true, "South Africa": true, "Turkey": true, "Unknown": true}

// regions returns the regions of an entry: its region field ("USA / Europe") or else the
// first tag of its name made only of region names ("(USA, Europe)").
func regions(field, name string) []string {
	var out []string
	if field != "" {
		for _, r := range strings.FieldsFunc(field, func(r rune) bool { return r == '/' || r == ',' }) {
			if r = strings.TrimSpace(r); r != "" {
				out = append(out, r)
			}
		}
		return out
	}
	for _, t := range tags(name) {
		parts := strings.Split(t, ",")
		ok := true
		for i, p := range parts {
			parts[i] = strings.TrimSpace(p)
			if !knownRegions[parts[i]] {
				ok = false
				break
			}
		}
		if ok {
			return parts
		}
	}
	return nil
}

// slugKey turns a base title into a URL-safe key: "Super Mario World" → "super-mario-world".
// Titles with letters outside a-z get a stable hash suffix.
func slugKey(title string) string {
	n := textnorm.Title(title)
	var b strings.Builder
	dash, dropped := false, false
	for _, r := range n {
		switch {
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9':
			b.WriteRune(r)
			dash = false
		case r == ' ':
			if b.Len() > 0 && !dash {
				b.WriteByte('-')
				dash = true
			}
		default:
			dropped = true
		}
	}
	s := strings.TrimSuffix(b.String(), "-")
	if s != "" && !dropped {
		return s
	}
	// non-latin letters: a hash keeps "'97 超少女" apart from other titles starting with 97
	h := fnv.New32a()
	_, _ = h.Write([]byte(n))
	if s == "" {
		return fmt.Sprintf("x%08x", h.Sum32())
	}
	return fmt.Sprintf("%s-x%08x", s, h.Sum32())
}
