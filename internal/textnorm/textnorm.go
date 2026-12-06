// Package textnorm normalises titles so releases and library entries can be compared.
package textnorm

import (
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// Title lower-cases, removes accents and apostrophes, turns "&" into "and" and every other
// non alphanumeric run into a single space: "Amélie's Café & Bar!" → "amelies cafe and bar".
func Title(s string) string {
	s = norm.NFD.String(s)
	var b strings.Builder
	space := true
	for _, r := range s {
		switch {
		case unicode.Is(unicode.Mn, r): // combining accents
		case r == '\'' || r == '’' || r == '`':
		case r == '&':
			if !space {
				b.WriteByte(' ')
			}
			b.WriteString("and ")
			space = true
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(unicode.ToLower(r))
			space = false
		default:
			if !space {
				b.WriteByte(' ')
				space = true
			}
		}
	}
	return strings.TrimSpace(b.String())
}

// FTSQuery turns a normalised title into an FTS5 query that matches all its words.
func FTSQuery(normTitle string) string {
	words := strings.Fields(normTitle)
	for i, w := range words {
		words[i] = `"` + w + `"`
	}
	return strings.Join(words, " ")
}
