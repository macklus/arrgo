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

// FTSPrefixQuery is FTSQuery with its last word as a prefix ("godfa" matches "godfather"),
// for searches typed as you go. A last word of one letter stays whole.
func FTSPrefixQuery(normTitle string) string {
	q := FTSQuery(normTitle)
	words := strings.Fields(normTitle)
	if len(words) == 0 || len([]rune(words[len(words)-1])) < 2 {
		return q
	}
	return q + "*"
}

// MatchScore is how well a title matches what was searched for, both normalised with Title:
// 100 the same, 70 the title starts with the query's words, 50 it has all of them, 30 it has
// all of them with the last one as the start of a word (typed as you go), 0 otherwise; extra
// words in the title take a little off. The best of several titles counts (translations,
// original and alternative titles).
func MatchScore(query string, titles ...string) int {
	qw := strings.Fields(query)
	if len(qw) == 0 {
		return 0
	}
	best := 0
	for _, t := range titles {
		tw := strings.Fields(t)
		if len(tw) == 0 {
			continue
		}
		score := 0
		switch {
		case strings.Join(tw, " ") == strings.Join(qw, " "):
			score = 100
		case len(tw) > len(qw) && strings.Join(tw[:len(qw)], " ") == strings.Join(qw, " "):
			score = 70
		case hasWords(tw, qw, false):
			score = 50
		case hasWords(tw, qw, true):
			score = 30
		}
		if score > 0 && score < 100 {
			score -= min(10, len(tw)-len(qw))
		}
		best = max(best, score)
	}
	return best
}

// hasWords says every word of q is in t (the last one as the start of a word with prefix).
func hasWords(t, q []string, prefix bool) bool {
	for i, w := range q {
		found := false
		for _, x := range t {
			if x == w || prefix && i == len(q)-1 && strings.HasPrefix(x, w) {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

var (
	romanToArabic = map[string]string{"ii": "2", "iii": "3", "iv": "4", "v": "5", "vi": "6", "vii": "7", "viii": "8", "ix": "9", "x": "10"}
	arabicToRoman = map[string]string{"2": "II", "3": "III", "4": "IV", "5": "V", "6": "VI", "7": "VII", "8": "VIII", "9": "IX", "10": "X"}
)

// Numerals is a title with its sequel number written the other way ("Rocky II" → "Rocky 2",
// "Rocky 2" → "Rocky II"), "" when it has none. Only the last word counts: a numeral inside a
// title ("V for Vendetta", "X-Men") is part of its name.
func Numerals(title string) string {
	w := strings.Fields(title)
	if len(w) < 2 {
		return ""
	}
	last := w[len(w)-1]
	if a, ok := romanToArabic[strings.ToLower(last)]; ok && last == strings.ToUpper(last) {
		w[len(w)-1] = a
		return strings.Join(w, " ")
	}
	if r, ok := arabicToRoman[last]; ok {
		w[len(w)-1] = r
		return strings.Join(w, " ")
	}
	return ""
}
