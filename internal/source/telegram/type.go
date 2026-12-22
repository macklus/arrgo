package telegram

import (
	"errors"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/source"
	"github.com/macklus/arrgo/internal/store"
)

// Type is the source type for Telegram channels, each one read with one of the accounts of
// Settings → Download sources → Telegram.
var Type = source.Type{Name: "telegram", Label: "Telegram channel", Fields: []core.Field{
	{Key: "account", Label: "Account", Type: "select", Required: true, Help: "The Telegram account that reads the channel: it must be able to see it (a member of a private channel)."},
	{Key: "channel", Label: "Channel", Type: "text", Required: true, Help: "@name, https://t.me/name, an invite link https://t.me/+... (private channels) or, for a private channel the account is already in, its id (-100…), its Telegram Web address (https://web.telegram.org/a/#-100…) or a message link (https://t.me/c/…). "},
}, New: func(d source.Deps, c store.Component) (core.Source, error) {
	if c.Get("channel") == "" {
		return nil, errors.New("channel is required")
	}
	if d.Telegram == nil {
		return nil, errors.New("telegram is not available")
	}
	return &Source{ID: c.ID, Label: c.Name, Ref: c.Get("channel"), Peers: d.Telegram.ForAccount(int64(c.Int("account", 0))), OnPack: d.OnTelegramPack}, nil
}}
