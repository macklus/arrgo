// Helpers added by arrgo on top of the port of the Sonarr and Radarr (GPL-3.0) language
// tables (Sonarr commit a9236f8c8240f11fdc55a66b359a277e34677c4e, Radarr commit
// 9deb1d9d5e6db63a3e072b16a21a49554516e47e): src/NzbDrone.Core/Parser/IsoLanguages.cs.
//
// Copyright (c) Team Sonarr / Team Radarr; ported to Go for arrgo.

package language

// Code is the ISO 639-1 code of a language ("multi" for Multi, "" for Unknown, Original,
// Any and languages without one). Both regional variants share their base code:
// Portuguese (Brazil) is "pt" and Spanish (Latino) is "es".
func (l Language) Code() string {
	if l == Multi {
		return "multi"
	}
	if iso := Get(TV, l); iso != nil {
		return iso.TwoLetterCode
	}
	if iso := Get(Movie, l); iso != nil {
		return iso.TwoLetterCode
	}
	return ""
}

// Code3 is the ISO 639-2/T code of a language ("" when it has none).
func (l Language) Code3() string {
	for _, app := range []App{TV, Movie} {
		if iso := Get(app, l); iso != nil && iso.ThreeLetterCode != "" {
			return iso.ThreeLetterCode
		}
	}
	return ""
}

// Codes returns the distinct codes of the languages, in order, skipping the ones without
// a code (Unknown, Original, Any).
func Codes(langs []Language) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, l := range langs {
		c := l.Code()
		if c == "" || seen[c] {
			continue
		}
		seen[c] = true
		out = append(out, c)
	}
	return out
}

// Primary sums the languages up in one code: "" when none is known, "multi" when Multi
// is present or there are several distinct codes, otherwise the only code.
func Primary(langs []Language) string {
	codes := Codes(langs)
	switch {
	case len(codes) == 0:
		return ""
	case len(codes) > 1:
		return "multi"
	default:
		return codes[0]
	}
}
