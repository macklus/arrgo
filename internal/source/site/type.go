package site

import (
	"errors"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/source"
	"github.com/macklus/arrgo/internal/store"
)

// Type is the source type for web sites read with CSS selectors.
var Type = source.Type{Name: "site", Label: "Web site (custom connector)", Fields: []core.Field{
	{Key: "url", Label: "Site address", Type: "text", Required: true, Help: "https://site.example — when the site moves to another domain, change only this."},
	{Key: "latest", Label: "Latest releases path", Type: "text", Help: "e.g. /torrents?page={page} ({page} enables Load all). Empty: the site is only searched."},
	{Key: "search", Label: "Search path", Type: "text", Help: "e.g. /search?q={query}. Empty: the site has no search."},
	{Key: "item", Label: "Release selector", Type: "text", Required: true, Help: "CSS selector of one release in a listing, e.g. table.torrents tr"},
	{Key: "title", Label: "Title selector", Type: "text", Help: "Inside the release, e.g. a.name (empty: the link's text)."},
	{Key: "link", Label: "Release page selector", Type: "text", Help: "Inside the release, the link to its page, e.g. a.name"},
	{Key: "download", Label: "Download selector", Type: "text", Required: true, Help: "The magnet, .torrent or file link, e.g. a[href^=\"magnet:\"]"},
	{Key: "detail", Label: "The download link is on the release page", Type: "bool"},
	{Key: "size", Label: "Size selector", Type: "text"},
	{Key: "date", Label: "Date selector", Type: "text"},
	source.SeedDaysField,
}, New: func(d source.Deps, c store.Component) (core.Source, error) {
	if c.Get("url") == "" {
		return nil, errors.New("the site address is required")
	}
	l := Layout{Latest: c.Get("latest"), Search: c.Get("search"), Item: c.Get("item"), Title: c.Get("title"),
		Link: c.Get("link"), Download: c.Get("download"), Size: c.Get("size"), Date: c.Get("date"), Detail: c.Bool("detail")}
	if err := l.Check(); err != nil {
		return nil, err
	}
	return &Source{ID: c.ID, Label: c.Name, BaseURL: c.Get("url"), Layout: l, Fetch: d.Fetch, MaxDetail: 50}, nil
}}
