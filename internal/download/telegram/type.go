package telegram

import (
	"errors"
	"path/filepath"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/download"
	"github.com/macklus/arrgo/internal/store"
)

// Type is the built-in Telegram download module (into /data/downloads/telegram).
var Type = download.Type{Name: "telegram", Label: "Telegram", Builtin: true,
	New: func(d download.Deps, _ store.Component) (core.Downloader, error) {
		if d.Telegram == nil {
			return nil, errors.New("telegram is not available")
		}
		return &Downloader{Peers: d.Telegram, Dir: filepath.Join(d.DataDir, "downloads", "telegram"), Log: d.Log}, nil
	}}
