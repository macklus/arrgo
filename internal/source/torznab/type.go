package torznab

import (
	"errors"
	"strconv"
	"strings"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/source"
	"github.com/macklus/arrgo/internal/store"
)

// Torznab is the source type for Torznab indexers (Jackett, Prowlarr).
var Torznab = source.Type{Name: "torznab", Label: "Torznab (Jackett, Prowlarr)", Fields: []core.Field{
	{Key: "url", Label: "URL", Type: "text", Required: true, Help: "Torznab endpoint of one indexer, e.g. http://jackett:9117/api/v2.0/indexers/1337x/results/torznab/ (Jackett's “all” address is refused: import every indexer of Jackett instead)."},
	{Key: "api_key", Label: "API key", Type: "password"},
	{Key: "categories", Label: "Categories", Type: "text", Default: "2000,5000", Help: "Comma separated Newznab categories polled (2000 movies, 5000 TV, 3000 audio, 7000 books, 1000 consoles, 4000 PC)."},
	source.SeedDaysField,
}, New: func(d source.Deps, c store.Component) (core.Source, error) { return build(d, c, false) }}

// Newznab is the source type for usenet indexers.
var Newznab = source.Type{Name: "newznab", Label: "Newznab (usenet indexer)", Fields: []core.Field{
	{Key: "url", Label: "URL", Type: "text", Required: true, Help: "Newznab API, e.g. https://indexer.example/api"},
	{Key: "api_key", Label: "API key", Type: "password"},
	{Key: "categories", Label: "Categories", Type: "text", Default: "2000,5000"},
}, New: func(d source.Deps, c store.Component) (core.Source, error) { return build(d, c, true) }}

func build(d source.Deps, c store.Component, usenet bool) (core.Source, error) {
	if c.Get("url") == "" {
		return nil, errors.New("url is required")
	}
	return &Source{ID: c.ID, Label: c.Name, URL: c.Get("url"), APIKey: c.Get("api_key"),
		Categories: intList(c.Get("categories")), Usenet: usenet, Fetch: d.Fetch}, nil
}

func intList(s string) []int {
	var out []int
	for _, p := range strings.Split(s, ",") {
		if n, err := strconv.Atoi(strings.TrimSpace(p)); err == nil {
			out = append(out, n)
		}
	}
	return out
}
