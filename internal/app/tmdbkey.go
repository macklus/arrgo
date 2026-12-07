package app

import "context"

// DefaultTMDBKey is arrgo's own TMDB key, set at release build time
// (-ldflags "-X github.com/macklus/arrgo/internal/app.DefaultTMDBKey=..."), so users do not
// need to request one. Empty in source builds.
var DefaultTMDBKey = ""

// TMDB key sources, most preferred first.
const (
	TMDBKeySettings = "settings" // entered in Settings → General
	TMDBKeyConfig   = "config"   // tmdb.api_key in config.yaml or ARRGO_TMDB_API_KEY
	TMDBKeyBuiltin  = "builtin"  // DefaultTMDBKey of the release
)

// tmdbKey returns the TMDB key in use and where it comes from: the user's own key wins
// over the one built into the release.
func (a *App) tmdbKey() (string, string) {
	if k := a.Repo.Setting(context.Background(), SettingTMDBKey, ""); k != "" {
		return k, TMDBKeySettings
	}
	if a.Cfg.TMDB.APIKey != "" {
		return a.Cfg.TMDB.APIKey, TMDBKeyConfig
	}
	if DefaultTMDBKey != "" {
		return DefaultTMDBKey, TMDBKeyBuiltin
	}
	return "", ""
}
