package rss

import (
	"errors"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/source"
	"github.com/macklus/arrgo/internal/store"
)

// Type is the source type for plain RSS feeds.
var Type = source.Type{Name: "rss", Label: "RSS feed", Fields: []core.Field{
	{Key: "url", Label: "Feed URL", Type: "text", Required: true},
	{Key: "usenet", Label: "Items are NZB files", Type: "bool"},
	source.SeedDaysField,
}, New: func(d source.Deps, c store.Component) (core.Source, error) {
	if c.Get("url") == "" {
		return nil, errors.New("url is required")
	}
	return &Source{ID: c.ID, Label: c.Name, URL: c.Get("url"), Usenet: c.Bool("usenet"), Fetch: d.Fetch}, nil
}}
