package usenet

import (
	"errors"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/download"
	"github.com/macklus/arrgo/internal/store"
)

// SABnzbdType is the SABnzbd download module.
var SABnzbdType = download.Type{Name: "sabnzbd", Label: "SABnzbd", Fields: []core.Field{
	{Key: "url", Label: "URL", Type: "text", Required: true, Default: "http://sabnzbd:8080"},
	{Key: "api_key", Label: "API key", Type: "password", Required: true, Help: "SABnzbd → Config → General → API Key."},
	{Key: "category", Label: "Category", Type: "text", Default: "arrgo", Advanced: true},
	{Key: "path_map", Label: "Remote path mapping", Type: "textarea", Help: "One \"remote=local\" per line when SABnzbd sees another path."},
}, New: func(d download.Deps, c store.Component) (core.Downloader, error) {
	if c.Get("url") == "" || c.Get("api_key") == "" {
		return nil, errors.New("url and api key are required")
	}
	return &SABnzbd{Label: c.Name, URL: c.Get("url"), APIKey: c.Get("api_key"), Category: c.Get("category"),
		PathMaps: download.ParsePathMaps(c.Get("path_map")), Fetch: d.Fetch}, nil
}}

// NZBGetType is the NZBGet download module.
var NZBGetType = download.Type{Name: "nzbget", Label: "NZBGet", Fields: []core.Field{
	{Key: "url", Label: "URL", Type: "text", Required: true, Default: "http://nzbget:6789"},
	{Key: "username", Label: "Username", Type: "text", Default: "nzbget"},
	{Key: "password", Label: "Password", Type: "password"},
	{Key: "category", Label: "Category", Type: "text", Default: "arrgo", Advanced: true},
	{Key: "path_map", Label: "Remote path mapping", Type: "textarea"},
}, New: func(d download.Deps, c store.Component) (core.Downloader, error) {
	if c.Get("url") == "" {
		return nil, errors.New("url is required")
	}
	return &NZBGet{Label: c.Name, URL: c.Get("url"), User: c.Get("username"), Password: c.Get("password"),
		Category: c.Get("category"), PathMaps: download.ParsePathMaps(c.Get("path_map")), Fetch: d.Fetch}, nil
}}
