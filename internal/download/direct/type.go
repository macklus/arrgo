package direct

import (
	"path/filepath"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/download"
	"github.com/macklus/arrgo/internal/store"
)

// Type is the built-in direct HTTP download module (into /data/downloads/http).
var Type = download.Type{Name: "http", Label: "Direct download", Builtin: true,
	New: func(d download.Deps, _ store.Component) (core.Downloader, error) {
		return &Client{Dir: filepath.Join(d.DataDir, "downloads", "http"), Fetch: d.Fetch, Log: d.Log}, nil
	}}
