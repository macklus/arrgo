package youtube

import (
	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/source"
	"github.com/macklus/arrgo/internal/store"
)

// Type is the source type for YouTube channels and playlists (and YouTube searches).
var Type = source.Type{Name: "youtube", Label: "YouTube channel or playlist", Fields: []core.Field{
	{Key: "url", Label: "Channel or playlist", Type: "text", Help: "https://www.youtube.com/@name or a playlist address. Empty: YouTube is only searched. Load all reads the whole channel."},
	{Key: "max", Label: "Videos per read", Type: "number", Default: "50", Help: "Newest videos read each time the source is read."},
}, New: func(d source.Deps, c store.Component) (core.Source, error) {
	return &Source{ID: c.ID, Label: c.Name, URL: c.Get("url"), Max: c.Int("max", 50), Tools: d.Tools}, nil
}}
