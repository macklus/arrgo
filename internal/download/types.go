package download

import (
	"log/slog"
	"path/filepath"
	"strings"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/store"
	"github.com/macklus/arrgo/internal/telegram"
)

// Deps are the shared services a download module may use.
type Deps struct {
	Fetch    core.Fetcher
	Log      *slog.Logger
	DataDir  string          // /data: built-in modules download into /data/downloads/<name>
	Telegram telegram.Picker // the account that reads each channel
	Tools    string          // folder of helper programs (yt-dlp); "" = found in PATH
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

// SafeFileName returns the last element of a file name that came from outside (an HTTP
// header, a URL, a Telegram message), or "" when nothing usable is left: no "..", no hidden
// names (they clash with the modules' own marker files), no NUL, at most 200 bytes.
func SafeFileName(name string) string {
	name = filepath.Base(strings.ReplaceAll(name, "\\", "/"))
	if name == "." || name == ".." || name == "/" || strings.ContainsRune(name, 0) || strings.HasPrefix(name, ".") {
		return ""
	}
	if len(name) > 200 { // most file systems stop at 255 bytes
		ext := filepath.Ext(name)
		if len(ext) > 20 {
			ext = ""
		}
		name = strings.ToValidUTF8(name[:200-len(ext)], "") + ext
	}
	return name
}
