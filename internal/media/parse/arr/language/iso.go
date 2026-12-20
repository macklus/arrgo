// Ported from Sonarr and Radarr (GPL-3.0) to Go for arrgo.
//
//	Sonarr src/NzbDrone.Core/Parser/IsoLanguages.cs, IsoLanguage.cs and the Iso639BTMap of
//	       src/NzbDrone.Core/Organizer/FileNameBuilder.cs (commit a9236f8c8240f11fdc55a66b359a277e34677c4e)
//	Radarr src/NzbDrone.Core/Parser/IsoLanguages.cs, IsoLanguage.cs and the Iso639BTMap of
//	       src/NzbDrone.Core/Organizer/FileNameBuilder.cs (commit 9deb1d9d5e6db63a3e072b16a21a49554516e47e)
//
// Copyright (c) Team Sonarr / Team Radarr; ported to Go for arrgo.

package language

import (
	"strings"
)

// IsoLanguage is upstream IsoLanguage: the ISO 639-1 code, an optional country code, the
// ISO 639-2/T code and the language. EnglishName only exists in Radarr's table.
type IsoLanguage struct {
	TwoLetterCode   string
	CountryCode     string
	ThreeLetterCode string
	EnglishName     string
	Language        Language
}

// isoTV is Sonarr's IsoLanguages.All.
var isoTV = []IsoLanguage{
	{"en", "", "eng", "", English},
	{"fr", "fr", "fra", "", French},
	{"es", "", "spa", "", Spanish},
	{"de", "de", "deu", "", German},
	{"it", "", "ita", "", Italian},
	{"da", "", "dan", "", Danish},
	{"nl", "", "nld", "", Dutch},
	{"ja", "", "jpn", "", Japanese},
	{"is", "", "isl", "", Icelandic},
	{"zh", "cn", "zho", "", Chinese},
	{"ru", "", "rus", "", Russian},
	{"pl", "", "pol", "", Polish},
	{"vi", "", "vie", "", Vietnamese},
	{"sv", "", "swe", "", Swedish},
	{"no", "", "nor", "", Norwegian},
	{"nb", "", "nob", "", Norwegian}, // Norwegian Bokmål
	{"fi", "", "fin", "", Finnish},
	{"tr", "", "tur", "", Turkish},
	{"pt", "pt", "por", "", Portuguese},
	{"nl", "", "nld", "", Flemish},
	{"el", "", "ell", "", Greek},
	{"ko", "", "kor", "", Korean},
	{"hu", "", "hun", "", Hungarian},
	{"he", "", "heb", "", Hebrew},
	{"lt", "", "lit", "", Lithuanian},
	{"cs", "", "ces", "", Czech},
	{"ar", "", "ara", "", Arabic},
	{"hi", "", "hin", "", Hindi},
	{"bg", "", "bul", "", Bulgarian},
	{"ml", "", "mal", "", Malayalam},
	{"uk", "", "ukr", "", Ukrainian},
	{"sk", "", "slk", "", Slovak},
	{"th", "th", "tha", "", Thai},
	{"pt", "br", "por", "", PortugueseBrazil},
	{"es", "mx", "spa", "", SpanishLatino},
	{"ro", "", "ron", "", Romanian},
	{"lv", "", "lav", "", Latvian},
	{"fa", "", "fas", "", Persian},
	{"ca", "", "cat", "", Catalan},
	{"hr", "", "hrv", "", Croatian},
	{"sr", "", "srp", "", Serbian},
	{"bs", "", "bos", "", Bosnian},
	{"et", "", "est", "", Estonian},
	{"ta", "", "tam", "", Tamil},
	{"id", "", "ind", "", Indonesian},
	{"mk", "", "mkd", "", Macedonian},
	{"sl", "", "slv", "", Slovenian},
	{"az", "", "aze", "", Azerbaijani},
	{"uz", "", "uzb", "", Uzbek},
	{"ms", "", "msa", "", Malay},
	{"ur", "", "urd", "", Urdu},
	{"rm", "", "roh", "", Romansh},
	{"ka", "", "kat", "", Georgian},
	{"ga", "", "gle", "", Irish},
}

// isoMovie is Radarr's IsoLanguages.All.
var isoMovie = []IsoLanguage{
	{"en", "", "eng", "English", English},
	{"fr", "fr", "fra", "French", French},
	{"es", "", "spa", "Spanish", Spanish},
	{"de", "de", "deu", "German", German},
	{"it", "", "ita", "Italian", Italian},
	{"da", "", "dan", "Danish", Danish},
	{"nl", "", "nld", "Dutch", Dutch},
	{"ja", "", "jpn", "Japanese", Japanese},
	{"is", "", "isl", "Icelandic", Icelandic},
	{"zh", "cn", "zho", "Chinese", Chinese},
	{"ru", "", "rus", "Russian", Russian},
	{"pl", "", "pol", "Polish", Polish},
	{"vi", "", "vie", "Vietnamese", Vietnamese},
	{"sv", "", "swe", "Swedish", Swedish},
	{"no", "", "nor", "Norwegian", Norwegian},
	{"nb", "", "nob", "Norwegian Bokmal", Norwegian},
	{"fi", "", "fin", "Finnish", Finnish},
	{"tr", "", "tur", "Turkish", Turkish},
	{"pt", "pt", "por", "Portuguese", Portuguese},
	{"el", "", "ell", "Greek", Greek},
	{"ko", "", "kor", "Korean", Korean},
	{"hu", "", "hun", "Hungarian", Hungarian},
	{"he", "", "heb", "Hebrew", Hebrew},
	{"cs", "", "ces", "Czech", Czech},
	{"hi", "", "hin", "Hindi", Hindi},
	{"th", "", "tha", "Thai", Thai},
	{"bg", "", "bul", "Bulgarian", Bulgarian},
	{"ro", "", "ron", "Romanian", Romanian},
	{"pt", "br", "", "Portuguese (Brazil)", PortugueseBrazil},
	{"ar", "", "ara", "Arabic", Arabic},
	{"uk", "", "ukr", "Ukrainian", Ukrainian},
	{"fa", "", "fas", "Persian", Persian},
	{"bn", "", "ben", "Bengali", Bengali},
	{"lt", "", "lit", "Lithuanian", Lithuanian},
	{"sk", "", "slk", "Slovak", Slovak},
	{"lv", "", "lav", "Latvian", Latvian},
	{"es", "mx", "spa", "Spanish (Latino)", SpanishLatino},
	{"ca", "", "cat", "Catalan", Catalan},
	{"hr", "", "hrv", "Croatian", Croatian},
	{"sr", "", "srp", "Serbian", Serbian},
	{"bs", "", "bos", "Bosnian", Bosnian},
	{"et", "", "est", "Estonian", Estonian},
	{"ta", "", "tam", "Tamil", Tamil},
	{"id", "", "ind", "Indonesian", Indonesian},
	{"te", "", "tel", "Telugu", Telugu},
	{"mk", "", "mkd", "Macedonian", Macedonian},
	{"sl", "", "slv", "Slovenian", Slovenian},
	{"ml", "", "mal", "Malayalam", Malayalam},
	{"kn", "", "kan", "Kannada", Kannada},
	{"sq", "", "sqi", "Albanian", Albanian},
	{"af", "", "afr", "Afrikaans", Afrikaans},
	{"mr", "", "mar", "Marathi", Marathi},
	{"tl", "", "tgl", "Tagalog", Tagalog},
	{"ur", "", "urd", "Urdu", Urdu},
	{"rm", "", "roh", "Romansh", Romansh},
	{"mn", "", "mon", "Mongolian", Mongolian},
	{"ka", "", "kat", "Georgian", Georgian},
	{"ga", "", "gle", "Irish", Irish},
}

// alternateTV and alternateMovie are AlternateIsoCodeMappings.
var alternateTV = map[string]Language{
	"cze":  Czech,
	"dut":  Dutch,
	"mac":  Macedonian,
	"rum":  Romanian,
	"yue":  Chinese,
	"zhtw": Chinese,
}

var alternateMovie = map[string]Language{
	"cn": Chinese,
}

// iso639BTTV and iso639BTMovie are FileNameBuilder.Iso639BTMap (ISO 639-2/B to 639-2/T).
var iso639BTTV = map[string]string{
	"alb": "sqi", "arm": "hye", "baq": "eus", "bur": "mya", "chi": "zho", "cze": "ces",
	"dut": "nld", "fre": "fra", "geo": "kat", "ger": "deu", "gre": "ell", "gsw": "deu",
	"ice": "isl", "mac": "mkd", "mao": "mri", "may": "msa", "per": "fas", "rum": "ron",
	"slo": "slk", "tib": "bod", "wel": "cym",
}

var iso639BTMovie = func() map[string]string {
	m := map[string]string{"khk": "mon", "mvf": "mon"}
	for k, v := range iso639BTTV {
		m[k] = v
	}
	return m
}()

func isoTable(app App) []IsoLanguage {
	if app == Movie {
		return isoMovie
	}
	return isoTV
}

// Find is upstream IsoLanguages.Find: an ISO 639-1 code (optionally with a "-country"
// suffix), an ISO 639-2 code or an alternate code. nil when unknown.
func Find(app App, isoCode string) *IsoLanguage {
	isoArray := strings.Split(isoCode, "-")
	langCode := strings.ToLower(isoArray[0])
	all := isoTable(app)

	alternates, btMap := alternateTV, iso639BTTV
	if app == Movie {
		alternates, btMap = alternateMovie, iso639BTMovie
		// Radarr checks the alternate codes first.
		if alt, ok := alternates[isoCode]; ok {
			return Get(app, alt)
		}
	}

	switch {
	case len([]rune(langCode)) == 2:
		// Lookup ISO639-1 code
		var found []IsoLanguage
		for _, l := range all {
			if l.TwoLetterCode == langCode {
				found = append(found, l)
			}
		}
		if len(isoArray) > 1 {
			country := strings.ToLower(isoArray[1])
			var byCountry, noCountry []IsoLanguage
			for _, l := range found {
				if l.CountryCode == country {
					byCountry = append(byCountry, l)
				}
				if l.CountryCode == "" {
					noCountry = append(noCountry, l)
				}
			}
			if len(byCountry) > 0 {
				found = byCountry
			} else {
				found = noCountry
			}
		}
		if len(found) == 0 {
			return nil
		}
		l := found[0]
		return &l
	case app == TV && alternates[isoCode] != Language{}:
		return Get(app, alternates[isoCode])
	case len([]rune(langCode)) == 3:
		// Lookup ISO639-2T code
		if mapped, ok := btMap[langCode]; ok {
			langCode = mapped
		}
		for _, l := range all {
			if l.ThreeLetterCode == langCode {
				return &l
			}
		}
	}
	return nil
}

// Get is upstream IsoLanguages.Get: the first entry of a language, nil when none.
func Get(app App, lang Language) *IsoLanguage {
	for _, l := range isoTable(app) {
		if l.Language == lang {
			return &l
		}
	}
	return nil
}

// FindByName is upstream IsoLanguages.FindByName: Sonarr matches the language name,
// Radarr the (trimmed) English name, both ignoring case.
func FindByName(app App, name string) *IsoLanguage {
	for _, l := range isoTable(app) {
		if app == Movie {
			if strings.EqualFold(l.EnglishName, strings.TrimSpace(name)) {
				return &l
			}
		} else if strings.EqualFold(l.Language.Name, name) {
			return &l
		}
	}
	return nil
}

// FindByCode looks a code up in Sonarr's table, then in Radarr's (which knows a few
// more languages). nil when neither knows it.
func FindByCode(code string) *IsoLanguage {
	if l := Find(TV, code); l != nil {
		return l
	}
	return Find(Movie, code)
}
