package library

import (
	"fmt"
	"strings"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/source"
	"github.com/macklus/arrgo/internal/store"
)

func connectorNames() []string {
	out := make([]string, 0, len(Connectors))
	for _, c := range Connectors {
		out = append(out, c.Name)
	}
	return out
}

// Type is the source type for digital libraries.
var Type = source.Type{Name: "library", Label: "Digital library (books, searched on demand)", Fields: []core.Field{
	{Key: "library", Label: "Library", Type: "select", Options: connectorNames(), Default: "gutenberg", Required: true,
		Help: "internetarchive: Internet Archive texts with a free download; gutenberg: Project Gutenberg (public domain)."},
	{Key: "url", Label: "Address", Type: "text", Help: "Empty: the library's own address. Set it to use a mirror or when the library moves."},
	{Key: "formats", Label: "Formats", Type: "text", Default: "epub,mobi,pdf", Help: "Formats taken, best first."},
}, New: func(d source.Deps, c store.Component) (core.Source, error) {
	conn, ok := ConnectorByName(c.Get("library"))
	if !ok {
		return nil, fmt.Errorf("unknown library %q", c.Get("library"))
	}
	base := strings.TrimRight(c.Get("url"), "/")
	if base == "" {
		base = conn.URL
	}
	var formats []string
	for _, f := range strings.Split(c.Get("formats"), ",") {
		if f = strings.ToLower(strings.TrimSpace(f)); f != "" {
			formats = append(formats, f)
		}
	}
	if len(formats) == 0 {
		formats = []string{"epub", "mobi", "pdf"}
	}
	return &Source{ID: c.ID, Label: c.Name, Connector: conn,
		Client: Client{Base: base, Fetch: d.Fetch, SourceID: c.ID, Formats: formats}}, nil
}}
