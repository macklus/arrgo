package youtube

import (
	"path/filepath"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/download"
	"github.com/macklus/arrgo/internal/store"
)

// Type is the built-in yt-dlp download module (into /data/downloads/youtube).
var Type = download.Type{Name: "youtube", Label: "YouTube (yt-dlp)", Builtin: true,
	New: func(d download.Deps, _ store.Component) (core.Downloader, error) {
		return &Client{Dir: filepath.Join(d.DataDir, "downloads", "youtube"), Tools: d.Tools, Log: d.Log}, nil
	}}
