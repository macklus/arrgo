package views

import "strings"

// Language is one choice of library language (TMDB language-region codes).
type Language struct {
	Code    string // es-ES
	Native  string // Español (España)
	English string // Spanish (Spain)
}

// Languages offered for the library. Titles come from the metadata provider's translations.
var Languages = []Language{
	{"en-US", "English (US)", "English (US)"},
	{"en-GB", "English (UK)", "English (UK)"},
	{"es-ES", "Español (España)", "Spanish (Spain)"},
	{"es-MX", "Español (Latinoamérica)", "Spanish (Latin America)"},
	{"ca-ES", "Català", "Catalan"},
	{"fr-FR", "Français", "French"},
	{"de-DE", "Deutsch", "German"},
	{"it-IT", "Italiano", "Italian"},
	{"pt-PT", "Português", "Portuguese"},
	{"pt-BR", "Português (Brasil)", "Portuguese (Brazil)"},
	{"nl-NL", "Nederlands", "Dutch"},
	{"sv-SE", "Svenska", "Swedish"},
	{"da-DK", "Dansk", "Danish"},
	{"nb-NO", "Norsk bokmål", "Norwegian"},
	{"fi-FI", "Suomi", "Finnish"},
	{"pl-PL", "Polski", "Polish"},
	{"cs-CZ", "Čeština", "Czech"},
	{"hu-HU", "Magyar", "Hungarian"},
	{"ro-RO", "Română", "Romanian"},
	{"el-GR", "Ελληνικά", "Greek"},
	{"tr-TR", "Türkçe", "Turkish"},
	{"ru-RU", "Русский", "Russian"},
	{"uk-UA", "Українська", "Ukrainian"},
	{"he-IL", "עברית", "Hebrew"},
	{"ar-SA", "العربية", "Arabic"},
	{"hi-IN", "हिन्दी", "Hindi"},
	{"ja-JP", "日本語", "Japanese"},
	{"ko-KR", "한국어", "Korean"},
	{"zh-CN", "中文 (简体)", "Chinese (Simplified)"},
	{"zh-TW", "中文 (繁體)", "Chinese (Traditional)"},
}

// Force modes of the library language.
const (
	ForceAll = "all" // existing and new items
	ForceNew = "new" // only items added from now on
)

// LanguageForm is the language choice (setup step and Settings → General).
type LanguageForm struct {
	Language string
	Force    string
}

// Country is a country whose release dates can be shown (ISO 3166-1 alpha-2).
type Country struct {
	Code string // ES
	Name string // Spain
}

// Countries offered for release dates: those of the library languages and a few more.
var Countries = []Country{
	{"AR", "Argentina"}, {"AU", "Australia"}, {"AT", "Austria"}, {"BE", "Belgium"}, {"BR", "Brazil"},
	{"CA", "Canada"}, {"CL", "Chile"}, {"CN", "China"}, {"CO", "Colombia"}, {"CZ", "Czechia"},
	{"DK", "Denmark"}, {"FI", "Finland"}, {"FR", "France"}, {"DE", "Germany"}, {"GR", "Greece"},
	{"HU", "Hungary"}, {"IN", "India"}, {"IE", "Ireland"}, {"IL", "Israel"}, {"IT", "Italy"},
	{"JP", "Japan"}, {"MX", "Mexico"}, {"NL", "Netherlands"}, {"NZ", "New Zealand"}, {"NO", "Norway"},
	{"PE", "Peru"}, {"PL", "Poland"}, {"PT", "Portugal"}, {"RO", "Romania"}, {"RU", "Russia"},
	{"SA", "Saudi Arabia"}, {"KR", "South Korea"}, {"ES", "Spain"}, {"SE", "Sweden"}, {"CH", "Switzerland"},
	{"TW", "Taiwan"}, {"TR", "Turkey"}, {"UA", "Ukraine"}, {"GB", "United Kingdom"}, {"US", "United States"},
}

// CountryName returns the name of a country code (the code itself when unknown).
func CountryName(code string) string {
	for _, c := range Countries {
		if c.Code == code {
			return c.Name
		}
	}
	return code
}

// LanguageCountry is the country of a library language ("es-ES" → ES; "" → US).
func LanguageCountry(lang string) string {
	if _, region, ok := strings.Cut(lang, "-"); ok && len(region) == 2 {
		return strings.ToUpper(region)
	}
	return "US"
}

// Flag is the emoji flag of a country code (regional indicator letters).
func Flag(code string) string {
	if len(code) != 2 {
		return ""
	}
	var b strings.Builder
	for _, r := range strings.ToUpper(code) {
		if r < 'A' || r > 'Z' {
			return ""
		}
		b.WriteRune(0x1F1E6 + r - 'A')
	}
	return b.String()
}
