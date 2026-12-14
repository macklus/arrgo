// Package registry builds the configurable components (sources, download clients, media
// servers, notifiers) from their rows in app.db, caches them and rebuilds them when the
// settings change. It also describes their settings so the web can render generic forms.
package registry

import "github.com/macklus/arrgo/internal/store"

// Field describes one setting of a component type.
type Field struct {
	Key      string
	Label    string
	Type     string // text | password | number | bool | textarea | select
	Default  string
	Help     string
	Options  []string // for select
	Required bool
}

// Spec describes a component type.
type Spec struct {
	Table  string
	Type   string
	Label  string
	Fields []Field
}

var kindField = Field{Key: "kind", Label: "Media kind", Type: "select", Options: []string{"", "movie", "tv", "music", "book"},
	Help: "Force the kind of every item of this source; empty guesses it from the category and title."}

// Specs lists every component type arrgo knows.
var Specs = []Spec{
	{Table: store.TableSources, Type: "torznab", Label: "Torznab (Jackett, Prowlarr)", Fields: []Field{
		{Key: "url", Label: "URL", Type: "text", Required: true, Help: "Torznab endpoint, e.g. http://jackett:9117/api/v2.0/indexers/all/results/torznab/"},
		{Key: "api_key", Label: "API key", Type: "password"},
		{Key: "categories", Label: "Categories", Type: "text", Default: "2000,5000", Help: "Comma separated Newznab categories polled (2000 movies, 5000 TV, 3000 audio, 7000 books)."},
		kindField,
	}},
	{Table: store.TableSources, Type: "newznab", Label: "Newznab (usenet indexer)", Fields: []Field{
		{Key: "url", Label: "URL", Type: "text", Required: true, Help: "Newznab API, e.g. https://indexer.example/api"},
		{Key: "api_key", Label: "API key", Type: "password"},
		{Key: "categories", Label: "Categories", Type: "text", Default: "2000,5000"},
		kindField,
	}},
	{Table: store.TableSources, Type: "telegram", Label: "Telegram channel", Fields: []Field{
		{Key: "channel", Label: "Channel", Type: "text", Required: true, Help: "@name, https://t.me/name, an invite link https://t.me/+... (private channels) or, for a private channel the account is already in, its id (-100…), its Telegram Web address (https://web.telegram.org/a/#-100…) or a message link (https://t.me/c/…). Log in first in Settings → Telegram."},
		kindField,
	}},
	{Table: store.TableSources, Type: "rss", Label: "RSS feed", Fields: []Field{
		{Key: "url", Label: "Feed URL", Type: "text", Required: true},
		{Key: "usenet", Label: "Items are NZB files", Type: "bool"},
		kindField,
	}},
	{Table: store.TableClients, Type: "qbittorrent", Label: "qBittorrent", Fields: []Field{
		{Key: "url", Label: "URL", Type: "text", Required: true, Default: "http://qbittorrent:8080"},
		{Key: "username", Label: "Username", Type: "text", Default: "admin"},
		{Key: "password", Label: "Password", Type: "password"},
		{Key: "category", Label: "Category", Type: "text", Default: "arrgo"},
		{Key: "save_path", Label: "Save path (as qBittorrent sees it)", Type: "text", Default: "/data/downloads/torrent"},
		{Key: "ratio", Label: "Seed ratio limit", Type: "number", Help: "0 keeps qBittorrent's default."},
		{Key: "seed_minutes", Label: "Seeding time limit (minutes)", Type: "number"},
		{Key: "remove_after_seeding", Label: "Remove torrents after seeding", Type: "bool", Default: "true"},
		{Key: "path_map", Label: "Remote path mapping", Type: "textarea", Help: "One \"remote=local\" per line when qBittorrent sees another path."},
	}},
	{Table: store.TableClients, Type: "sabnzbd", Label: "SABnzbd", Fields: []Field{
		{Key: "url", Label: "URL", Type: "text", Required: true, Default: "http://sabnzbd:8080"},
		{Key: "api_key", Label: "API key", Type: "password", Required: true, Help: "SABnzbd → Config → General → API Key."},
		{Key: "category", Label: "Category", Type: "text", Default: "arrgo"},
		{Key: "path_map", Label: "Remote path mapping", Type: "textarea", Help: "One \"remote=local\" per line when SABnzbd sees another path."},
	}},
	{Table: store.TableClients, Type: "nzbget", Label: "NZBGet", Fields: []Field{
		{Key: "url", Label: "URL", Type: "text", Required: true, Default: "http://nzbget:6789"},
		{Key: "username", Label: "Username", Type: "text", Default: "nzbget"},
		{Key: "password", Label: "Password", Type: "password"},
		{Key: "category", Label: "Category", Type: "text", Default: "arrgo"},
		{Key: "path_map", Label: "Remote path mapping", Type: "textarea"},
	}},
	{Table: store.TableMediaServers, Type: "jellyfin", Label: "Jellyfin", Fields: []Field{
		{Key: "url", Label: "URL", Type: "text", Required: true, Default: "http://jellyfin:8096"},
		{Key: "token", Label: "API key", Type: "password", Required: true, Help: "Jellyfin Dashboard → API Keys."},
		{Key: "path_map", Label: "Path mapping", Type: "textarea", Help: "One \"arrgo path=server path\" per line, e.g. /data/media=/media."},
	}},
	{Table: store.TableMediaServers, Type: "emby", Label: "Emby", Fields: []Field{
		{Key: "url", Label: "URL", Type: "text", Required: true, Default: "http://emby:8096"},
		{Key: "token", Label: "API key", Type: "password", Required: true},
		{Key: "path_map", Label: "Path mapping", Type: "textarea"},
	}},
	{Table: store.TableMediaServers, Type: "plex", Label: "Plex", Fields: []Field{
		{Key: "url", Label: "URL", Type: "text", Required: true, Default: "http://plex:32400"},
		{Key: "token", Label: "X-Plex-Token", Type: "password", Required: true},
		{Key: "path_map", Label: "Path mapping", Type: "textarea"},
	}},
	{Table: store.TableMediaServers, Type: "kodi", Label: "Kodi", Fields: []Field{
		{Key: "url", Label: "URL", Type: "text", Required: true, Default: "http://kodi:8080"},
		{Key: "user", Label: "Username", Type: "text"},
		{Key: "password", Label: "Password", Type: "password"},
		{Key: "audio", Label: "Music library", Type: "bool"},
		{Key: "path_map", Label: "Path mapping", Type: "textarea"},
	}},
}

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
			{Key: "path", Label: "Executable path", Type: "text", Required: true, Help: "Receives ARRGO_EVENT_TYPE, ARRGO_EVENT_TITLE and ARRGO_EVENT_MESSAGE."},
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
		Spec{Table: store.TableImportLists, Type: "trakt_list", Label: "Trakt list", Fields: append([]Field{
			{Key: "user", Label: "Trakt user", Type: "text", Required: true, Help: "The owner of the list: https://trakt.tv/users/<user>/lists/<list>. Needs Trakt connected in Settings → Providers."},
			{Key: "list", Label: "List", Type: "text", Required: true, Help: "The list's slug or id. The list must be public."},
		}, common[1:]...)},
		Spec{Table: store.TableImportLists, Type: "trakt_watchlist", Label: "Trakt watchlist", Fields: append([]Field{
			{Key: "user", Label: "Trakt user", Type: "text", Required: true, Help: "A user with a public watchlist. Needs Trakt connected in Settings → Providers."},
		}, common[1:]...)},
		Spec{Table: store.TableImportLists, Type: "trakt_popular", Label: "Trakt popular", Fields: append([]Field{
			{Key: "limit", Label: "Top N", Type: "number", Default: "10"},
		}, common...)},
		Spec{Table: store.TableImportLists, Type: "trakt_trending", Label: "Trakt trending", Fields: append([]Field{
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
