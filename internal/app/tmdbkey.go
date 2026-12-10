package app

import "context"

// DefaultTMDBKey is arrgo's own TMDB key, set at release build time
// (-ldflags "-X github.com/macklus/arrgo/internal/app.DefaultTMDBKey=..."), so users do not
// need to request one. Empty in source builds.
var DefaultTMDBKey = ""

// TMDB key sources, most preferred first.
const (
	TMDBKeySettings = "settings" // entered in Settings → Providers → Metadata providers
	TMDBKeyConfig   = "config"   // tmdb.api_key in config.yaml or ARRGO_TMDB_API_KEY
	TMDBKeyBuiltin  = "builtin"  // DefaultTMDBKey of the release
)

// tmdbKey returns the TMDB key in use and where it comes from: the user's own key wins
// over the one built into the release. The shared key is only used with a local catalog
// of movies and TV (IMDb or TMDB) enabled: titles then resolve locally and TMDB is only
// asked for the details of what is added or opened. Without a catalog every lookup goes
// to TMDB, and that needs the user's own key.
func (a *App) tmdbKey() (string, string) {
	if k := a.Repo.Setting(context.Background(), SettingTMDBKey, ""); k != "" {
		return k, TMDBKeySettings
	}
	if a.Cfg.TMDB.APIKey != "" {
		return a.Cfg.TMDB.APIKey, TMDBKeyConfig
	}
	if DefaultTMDBKey != "" && (a.CatalogEnabled("imdb") || a.CatalogEnabled("tmdb")) {
		return DefaultTMDBKey, TMDBKeyBuiltin
	}
	return "", ""
}
