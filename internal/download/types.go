package download

import (
	"log/slog"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/store"
	"github.com/macklus/arrgo/internal/telegram"
)

// Deps are the shared services a download module may use.
type Deps struct {
	Fetch    core.Fetcher
	Log      *slog.Logger
	DataDir  string // /data: built-in modules download into /data/downloads/<name>
	Telegram *telegram.Peers
	Tools    string // folder of helper programs (yt-dlp); "" = found in PATH
}

// Type is one kind of download module. Each module lives in its own folder (qbit, usenet,
// direct, telegram...) and declares its Type; the list is in internal/registry/plugins.go.
type Type struct {
	Name   string // stored in the settings: qbittorrent, sabnzbd...
	Label  string
	Fields []core.Field
	// Builtin modules need no settings and always exist (direct HTTP, Telegram): New is
	// called once with an empty component.
	Builtin bool
	New     func(d Deps, c store.Component) (core.Downloader, error)
}
