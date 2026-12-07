package views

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
