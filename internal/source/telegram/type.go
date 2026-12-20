package telegram

import (
	"errors"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/source"
	"github.com/macklus/arrgo/internal/store"
)

// Type is the source type for Telegram channels, read with the account logged in from
// Settings → Telegram.
var Type = source.Type{Name: "telegram", Label: "Telegram channel", Fields: []core.Field{
	{Key: "channel", Label: "Channel", Type: "text", Required: true, Help: "@name, https://t.me/name, an invite link https://t.me/+... (private channels) or, for a private channel the account is already in, its id (-100…), its Telegram Web address (https://web.telegram.org/a/#-100…) or a message link (https://t.me/c/…). Log in first in Settings → Telegram."},
}, New: func(d source.Deps, c store.Component) (core.Source, error) {
	if c.Get("channel") == "" {
		return nil, errors.New("channel is required")
	}
	if d.Telegram == nil {
		return nil, errors.New("telegram is not available")
	}
	return &Source{ID: c.ID, Label: c.Name, Ref: c.Get("channel"), Peers: d.Telegram, OnPack: d.OnTelegramPack}, nil
}}
