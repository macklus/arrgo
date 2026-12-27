package qbit

import (
	"errors"
	"strconv"
	"strings"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/download"
	"github.com/macklus/arrgo/internal/store"
)

// Type is the qBittorrent download module.
var Type = download.Type{Name: "qbittorrent", Label: "qBittorrent", Fields: []core.Field{
	{Key: "url", Label: "URL", Type: "text", Required: true, Default: "http://qbittorrent:8080"},
	{Key: "username", Label: "Username", Type: "text", Default: "admin"},
	{Key: "password", Label: "Password", Type: "password"},
	{Key: "category", Label: "Category", Type: "text", Default: "arrgo", Advanced: true},
	{Key: "save_path", Label: "Save path (as qBittorrent sees it)", Type: "text", Default: "/data/downloads/torrent", Advanced: true},
	{Key: "ratio", Label: "Seed ratio limit", Type: "number", Help: "0 keeps qBittorrent's default.", Advanced: true},
	{Key: "seed_minutes", Label: "Seeding time limit (minutes)", Type: "number", Advanced: true},
	{Key: "remove_after_seeding", Label: "Remove torrents after seeding", Type: "bool", Default: "true"},
	{Key: "path_map", Label: "Remote path mapping", Type: "textarea", Help: "One \"remote=local\" per line when qBittorrent sees another path.", Advanced: true},
}, New: func(d download.Deps, c store.Component) (core.Downloader, error) {
	if c.Get("url") == "" {
		return nil, errors.New("url is required")
	}
	ratio, _ := strconv.ParseFloat(strings.TrimSpace(c.Get("ratio")), 64)
	return &Client{Label: c.Name, URL: c.Get("url"), Username: c.Get("username"), Password: c.Get("password"),
		Category: c.Get("category"), SavePath: c.Get("save_path"), RatioMax: ratio,
		SeedMin: c.Int("seed_minutes", 0), PathMaps: download.ParsePathMaps(c.Get("path_map")), Fetch: d.Fetch}, nil
}}
