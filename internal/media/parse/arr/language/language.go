// Ported from Sonarr and Radarr (GPL-3.0) to Go for arrgo.
//
//	Sonarr src/NzbDrone.Core/Languages/Language.cs (commit a9236f8c8240f11fdc55a66b359a277e34677c4e)
//	Radarr src/NzbDrone.Core/Languages/Language.cs (commit 9deb1d9d5e6db63a3e072b16a21a49554516e47e)
//
// Copyright (c) Team Sonarr / Team Radarr; ported to Go for arrgo.

// Package language is a port of the language parsers of Sonarr (TV) and Radarr (movies):
// release-title languages, subtitle file languages and tags, and the ISO 639 lookup
// tables. Sonarr and Radarr share most language names but number them differently, so a
// Language carries both ids; every upstream function that differs between them takes an
// App (or has a TV / Movie variant).
package language

import (
	"fmt"
	"strings"
)

// App selects whose behaviour (and whose ids and tables) to follow.
type App int

const (
	// TV follows Sonarr.
	TV App = iota
	// Movie follows Radarr.
	Movie
)

// NoID marks a language that does not exist in one of the two apps.
const NoID = -1 << 31

// Language is one upstream language. Two languages are equal when their names are.
type Language struct {
	Name    string // upstream Language.Name (also its ToString)
	TVID    int    // Sonarr id, NoID when Sonarr does not have it
	MovieID int    // Radarr id, NoID when Radarr does not have it
}

// String is upstream Language.ToString.
func (l Language) String() string { return l.Name }

// ID is the language id in an app (ok false when the app does not have it).
func (l Language) ID(app App) (int, bool) {
	id := l.TVID
	if app == Movie {
		id = l.MovieID
	}
	return id, id != NoID
}

// The languages of Sonarr and Radarr (the union of both lists).
var (
	Unknown          = Language{"Unknown", 0, 0}
	English          = Language{"English", 1, 1}
	French           = Language{"French", 2, 2}
	Spanish          = Language{"Spanish", 3, 3}
	German           = Language{"German", 4, 4}
	Italian          = Language{"Italian", 5, 5}
	Danish           = Language{"Danish", 6, 6}
	Dutch            = Language{"Dutch", 7, 7}
	Japanese         = Language{"Japanese", 8, 8}
	Icelandic        = Language{"Icelandic", 9, 9}
	Chinese          = Language{"Chinese", 10, 10}
	Russian          = Language{"Russian", 11, 11}
	Polish           = Language{"Polish", 12, 12}
	Vietnamese       = Language{"Vietnamese", 13, 13}
	Swedish          = Language{"Swedish", 14, 14}
	Norwegian        = Language{"Norwegian", 15, 15}
	Finnish          = Language{"Finnish", 16, 16}
	Turkish          = Language{"Turkish", 17, 17}
	Portuguese       = Language{"Portuguese", 18, 18}
	Flemish          = Language{"Flemish", 19, 19}
	Greek            = Language{"Greek", 20, 20}
	Korean           = Language{"Korean", 21, 21}
	Hungarian        = Language{"Hungarian", 22, 22}
	Hebrew           = Language{"Hebrew", 23, 23}
	Lithuanian       = Language{"Lithuanian", 24, 24}
	Czech            = Language{"Czech", 25, 25}
	Arabic           = Language{"Arabic", 26, 31}
	Hindi            = Language{"Hindi", 27, 26}
	Bulgarian        = Language{"Bulgarian", 28, 29}
	Malayalam        = Language{"Malayalam", 29, 48}
	Ukrainian        = Language{"Ukrainian", 30, 32}
	Slovak           = Language{"Slovak", 31, 35}
	Thai             = Language{"Thai", 32, 28}
	PortugueseBrazil = Language{"Portuguese (Brazil)", 33, 30} // Radarr: PortugueseBR
	SpanishLatino    = Language{"Spanish (Latino)", 34, 37}
	Romanian         = Language{"Romanian", 35, 27}
	Latvian          = Language{"Latvian", 36, 36}
	Persian          = Language{"Persian", 37, 33}
	Catalan          = Language{"Catalan", 38, 38}
	Croatian         = Language{"Croatian", 39, 39}
	Serbian          = Language{"Serbian", 40, 40}
	Bosnian          = Language{"Bosnian", 41, 41}
	Estonian         = Language{"Estonian", 42, 42}
	Tamil            = Language{"Tamil", 43, 43}
	Indonesian       = Language{"Indonesian", 44, 44}
	Macedonian       = Language{"Macedonian", 45, 46}
	Slovenian        = Language{"Slovenian", 46, 47}
	Azerbaijani      = Language{"Azerbaijani", 47, NoID}
	Uzbek            = Language{"Uzbek", 48, NoID}
	Malay            = Language{"Malay", 49, NoID}
	Urdu             = Language{"Urdu", 50, 54}
	Romansh          = Language{"Romansh", 51, 55}
	Georgian         = Language{"Georgian", 52, 57}
	Irish            = Language{"Irish", 53, 58}
	Bengali          = Language{"Bengali", NoID, 34}
	Telugu           = Language{"Telugu", NoID, 45}
	Kannada          = Language{"Kannada", NoID, 49}
	Albanian         = Language{"Albanian", NoID, 50}
	Afrikaans        = Language{"Afrikaans", NoID, 51}
	Marathi          = Language{"Marathi", NoID, 52}
	Tagalog          = Language{"Tagalog", NoID, 53}
	Mongolian        = Language{"Mongolian", NoID, 56}
	Any              = Language{"Any", NoID, -1}
	Original         = Language{"Original", -2, -2}

	// Multi is not an upstream language: arrgo uses it for releases tagged MULTi, which
	// the upstream language parsers do not report.
	Multi = Language{"Multi", NoID, NoID}
)

// allTV is Sonarr's Language.All, in its order.
var allTV = []Language{
	Unknown, English, French, Spanish, German, Italian, Danish, Dutch, Japanese, Icelandic,
	Chinese, Russian, Polish, Vietnamese, Swedish, Norwegian, Finnish, Turkish, Portuguese,
	Flemish, Greek, Korean, Hungarian, Hebrew, Lithuanian, Czech, Arabic, Hindi, Bulgarian,
	Malayalam, Ukrainian, Slovak, Thai, PortugueseBrazil, SpanishLatino, Romanian, Latvian,
	Persian, Catalan, Croatian, Serbian, Bosnian, Estonian, Tamil, Indonesian, Macedonian,
	Slovenian, Azerbaijani, Uzbek, Malay, Urdu, Romansh, Georgian, Irish, Original,
}

// allMovie is Radarr's Language.All, in its order.
var allMovie = []Language{
	Unknown, English, French, Spanish, German, Italian, Danish, Dutch, Japanese, Icelandic,
	Chinese, Russian, Polish, Vietnamese, Swedish, Norwegian, Finnish, Turkish, Portuguese,
	Flemish, Greek, Korean, Hungarian, Hebrew, Lithuanian, Czech, Romanian, Hindi, Thai,
	Bulgarian, PortugueseBrazil, Arabic, Ukrainian, Persian, Bengali, Slovak, Latvian,
	SpanishLatino, Catalan, Croatian, Serbian, Bosnian, Estonian, Tamil, Indonesian, Telugu,
	Macedonian, Slovenian, Malayalam, Kannada, Albanian, Afrikaans, Marathi, Tagalog, Urdu,
	Romansh, Mongolian, Georgian, Irish, Any, Original,
}

// All is upstream Language.All for an app (a copy, in upstream order).
func All(app App) []Language {
	src := allTV
	if app == Movie {
		src = allMovie
	}
	return append([]Language(nil), src...)
}

// FindByID is upstream Language.FindById (an error replaces the ArgumentException).
func FindByID(app App, id int) (Language, error) {
	if id == 0 {
		return Unknown, nil
	}
	for _, l := range All(app) {
		if lid, ok := l.ID(app); ok && lid == id {
			return l, nil
		}
	}
	return Unknown, fmt.Errorf("ID %d does not match a known language", id)
}

// FromName is upstream `(Language)string`: a case-insensitive match on the name.
func FromName(app App, name string) (Language, error) {
	for _, l := range All(app) {
		if strings.EqualFold(l.Name, name) {
			return l, nil
		}
	}
	return Unknown, fmt.Errorf("language %q does not match a known language", name)
}
