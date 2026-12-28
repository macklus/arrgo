// Package registry builds the configurable components (sources, download clients, media
// servers, notifiers) from their rows in app.db, caches them and rebuilds them when the
// settings change. It also describes their settings so the web can render generic forms.
package registry

import (
	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/store"
)

// Field describes one setting of a component type.
type Field = core.Field

// Spec describes a component type.
type Spec struct {
	Table  string
	Type   string
	Label  string
	Fields []Field
}

// kindField is added to every source: the media kind of all its items.
var kindField = Field{Key: "kind", Label: "Media kind", Type: "select", Options: kindOptions(),
	Help: "Force the kind of every item of this source; empty guesses it from the category and title."}

// languageField is added to every source: the language of everything it has (a Spanish
// tracker, a channel in French). It applies to the releases whose names do not say theirs.
var languageField = Field{Key: "language", Label: "Language of its releases", Type: "select",
	Options: []string{"", "es", "en", "fr", "de", "it", "pt", "ru", "ja", "multi"},
	Labels: map[string]string{"": "Said by each release", "es": "Spanish", "en": "English", "fr": "French", "de": "German",
		"it": "Italian", "pt": "Portuguese", "ru": "Russian", "ja": "Japanese", "multi": "Multi (several audio languages)"},
	Help: "Every release of this source is in this language: it applies to the releases whose names do not say theirs (a name that says another language or \"multi\" keeps it), for the language filter of Available and the profiles' preferred languages."}

func kindOptions() []string {
	out := []string{""}
	for _, k := range core.Kinds {
		out = append(out, string(k))
	}
	return out
}

// pluginSpecs describes the sources and download modules from their Types.
func pluginSpecs() []Spec {
	var out []Spec
	for _, t := range Sources {
		out = append(out, Spec{Table: store.TableSources, Type: t.Name, Label: t.Label, Fields: append(append([]Field{}, t.Fields...), kindField, languageField)})
	}
	for _, t := range Downloads {
		if !t.Builtin {
			out = append(out, Spec{Table: store.TableClients, Type: t.Name, Label: t.Label, Fields: t.Fields})
		}
	}
	return out
}

// Specs lists every component type arrgo knows.
var Specs = append(pluginSpecs(), []Spec{
	{Table: store.TableMediaServers, Type: "jellyfin", Label: "Jellyfin", Fields: []Field{
		{Key: "url", Label: "URL", Type: "text", Required: true, Default: "http://jellyfin:8096"},
		{Key: "token", Label: "API key", Type: "password", Required: true, Help: "Jellyfin Dashboard → API Keys."},
		{Key: "path_map", Label: "Path mapping", Type: "textarea", Help: "One \"arrgo path=server path\" per line, e.g. /data/media=/media.", Advanced: true},
	}},
	{Table: store.TableMediaServers, Type: "emby", Label: "Emby", Fields: []Field{
		{Key: "url", Label: "URL", Type: "text", Required: true, Default: "http://emby:8096"},
		{Key: "token", Label: "API key", Type: "password", Required: true},
		{Key: "path_map", Label: "Path mapping", Type: "textarea", Advanced: true},
	}},
	{Table: store.TableMediaServers, Type: "plex", Label: "Plex", Fields: []Field{
		{Key: "url", Label: "URL", Type: "text", Required: true, Default: "http://plex:32400"},
		{Key: "token", Label: "X-Plex-Token", Type: "password", Required: true},
		{Key: "path_map", Label: "Path mapping", Type: "textarea", Advanced: true},
	}},
	{Table: store.TableMediaServers, Type: "kodi", Label: "Kodi", Fields: []Field{
		{Key: "url", Label: "URL", Type: "text", Required: true, Default: "http://kodi:8080"},
		{Key: "user", Label: "Username", Type: "text"},
		{Key: "password", Label: "Password", Type: "password"},
		{Key: "audio", Label: "Music library", Type: "bool"},
		{Key: "path_map", Label: "Path mapping", Type: "textarea", Advanced: true},
	}},
}...)

func init() {
	Specs = append(Specs,
		Spec{Table: store.TableNotifiers, Type: "telegram", Label: "Telegram bot", Fields: []Field{
			{Key: "token", Label: "Bot token", Type: "password", Required: true, Help: "From @BotFather."},
			{Key: "chat_id", Label: "Chat id", Type: "text", Required: true, Help: "Your user id or a group/channel id (the bot must be a member)."},
		}},
		Spec{Table: store.TableNotifiers, Type: "discord", Label: "Discord", Fields: []Field{
			{Key: "webhook", Label: "Webhook URL", Type: "password", Required: true},
		}},
		Spec{Table: store.TableNotifiers, Type: "ntfy", Label: "ntfy", Fields: []Field{
			{Key: "server", Label: "Server", Type: "text", Default: "https://ntfy.sh"},
			{Key: "topic", Label: "Topic", Type: "text", Required: true},
			{Key: "token", Label: "Access token", Type: "password"},
		}},
		Spec{Table: store.TableNotifiers, Type: "gotify", Label: "Gotify", Fields: []Field{
			{Key: "url", Label: "Server URL", Type: "text", Required: true},
			{Key: "token", Label: "Application token", Type: "password", Required: true},
		}},
		Spec{Table: store.TableNotifiers, Type: "email", Label: "Email (SMTP)", Fields: []Field{
			{Key: "host", Label: "SMTP host", Type: "text", Required: true},
			{Key: "port", Label: "Port", Type: "number", Default: "587"},
			{Key: "user", Label: "Username", Type: "text"},
			{Key: "password", Label: "Password", Type: "password"},
			{Key: "from", Label: "From", Type: "text", Required: true},
			{Key: "to", Label: "To (comma separated)", Type: "text", Required: true},
		}},
		Spec{Table: store.TableNotifiers, Type: "webhook", Label: "Webhook (JSON POST)", Fields: []Field{
			{Key: "url", Label: "URL", Type: "text", Required: true},
			{Key: "header", Label: "Extra header (Name: value)", Type: "password"},
		}},
		Spec{Table: store.TableNotifiers, Type: "script", Label: "Script", Fields: []Field{
			{Key: "path", Label: "Script", Type: "text", Required: true, Help: "A program inside /config/scripts (its name, or a path inside that folder). Receives ARRGO_EVENT_TYPE, ARRGO_EVENT_TITLE and ARRGO_EVENT_MESSAGE."},
		}},
	)
}

func init() {
	common := []Field{
		{Key: "kind", Label: "Media kind", Type: "select", Options: []string{"movie", "tv"}, Default: "movie"},
		{Key: "monitor", Label: "Monitor (series)", Type: "select", Options: []string{"all", "future", "first_season", "last_season", "none"}, Default: "all"},
		{Key: "search", Label: "Search new items at once", Type: "bool", Default: "true"},
		{Key: "unmonitored", Label: "Add unmonitored", Type: "bool"},
	}
	Specs = append(Specs,
		Spec{Table: store.TableImportLists, Type: "tmdb_list", Label: "TMDB list", Fields: append([]Field{
			{Key: "list_id", Label: "List id", Type: "text", Required: true, Help: "The number in https://www.themoviedb.org/list/<id>."},
		}, common[1:]...)},
		Spec{Table: store.TableImportLists, Type: "tmdb_popular", Label: "TMDB popular", Fields: append([]Field{
			{Key: "limit", Label: "Top N", Type: "number", Default: "10"},
		}, common...)},
		Spec{Table: store.TableImportLists, Type: "ids", Label: "List of ids (text URL)", Fields: append([]Field{
			{Key: "url", Label: "URL", Type: "text", Required: true, Help: "Plain text, one id per line: tmdb:603, mbid:..., olid:..."},
		}, common...)},
	)
}

// SpecsFor returns the specs of a table.
func SpecsFor(table string) []Spec {
	var out []Spec
	for _, s := range Specs {
		if s.Table == table {
			out = append(out, s)
		}
	}
	return out
}

// SpecFor returns the spec of a table and type.
func SpecFor(table, typ string) (Spec, bool) {
	for _, s := range Specs {
		if s.Table == table && s.Type == typ {
			return s, true
		}
	}
	return Spec{}, false
}

// Register adds a spec (used by kinds of components added in later packages).
func Register(s Spec) { Specs = append(Specs, s) }
