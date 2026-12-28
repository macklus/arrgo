package tv

import (
	"regexp"
	"strings"
)

var (
	// The episode number of a release name: S05E01, s05e01e02, 5x01.
	episodeNumRe = regexp.MustCompile(`(?i)(?:\bS\d{1,2}E\d{1,3}(?:-?E\d{1,3})*|\b\d{1,2}x\d{2,3})\b`)
	// Where the episode title ends: a bracket, a quality, a source or a codec.
	episodeEndRe = regexp.MustCompile(`(?i)[\[\(]|\b(?:\d{3,4}p|4k|uhd|hdtv|web(?:-?dl|-?rip)?|bluray|bdrip|brrip|dvdrip|hdrip|x26[45]|h\.?26[45]|hevc|xvid|aac|ac3|dd5|proper|repack|multi|dual|castellano|spanish|english|vose?|subs?)\b`)
)

// EpisodeName is the episode title a release name carries after its episode number:
// "Gran hermano VIP - S05E01 - Gala 1 [720p h264]" → "Gala 1". "" when it carries none
// ("Show.S01E01.720p.HDTV.x264-GRP").
func EpisodeName(release string) string {
	loc := episodeNumRe.FindStringIndex(release)
	if loc == nil {
		return ""
	}
	rest := release[loc[1]:]
	if end := episodeEndRe.FindStringIndex(rest); end != nil {
		rest = rest[:end[0]]
	}
	if !strings.Contains(strings.TrimSpace(rest), " ") {
		rest = strings.NewReplacer(".", " ", "_", " ").Replace(rest) // a scene name: dots for spaces
	}
	rest = strings.Trim(rest, " -._:|·")
	if len([]rune(rest)) < 2 {
		return ""
	}
	return strings.Join(strings.Fields(rest), " ")
}
