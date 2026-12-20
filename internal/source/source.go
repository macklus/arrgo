// Package source describes the content providers arrgo indexes: each one lives in its own
// folder (torznab, rss, telegram...) and declares a Type with its settings and constructor.
// The list of types is in internal/registry/plugins.go: adding a source is one folder and one
// line there.
package source

import (
	"context"
	"log/slog"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/store"
	"github.com/macklus/arrgo/internal/telegram"
)

// Deps are the shared services a source may use.
type Deps struct {
	Fetch core.Fetcher // HTTP with browser fingerprint and Cloudflare solver
	Log   *slog.Logger
	// Telegram resolves channels of the logged-in account; OnTelegramPack receives index
	// packs posted to a channel.
	Telegram       *telegram.Peers
	OnTelegramPack func(ctx context.Context, ch telegram.Channel, m telegram.Message)
	// Tools is the folder of helper programs (yt-dlp); "" = found in PATH.
	Tools string
}

// Type is one kind of source.
type Type struct {
	Name   string // stored in the settings: torznab, rss, telegram...
	Label  string // shown when adding one
	Fields []core.Field
	New    func(d Deps, c store.Component) (core.Source, error)
}
