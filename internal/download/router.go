// Package download picks the Downloader from the SourceRef scheme.
package download

import (
	"fmt"

	"github.com/macklus/arrgo/internal/core"
)

type Router struct{ Clients []core.Downloader }

func (r *Router) For(ref core.SourceRef) (core.Downloader, error) {
	for _, c := range r.Clients {
		if c.Handles(ref) {
			return c, nil
		}
	}
	return nil, fmt.Errorf("no download client accepts %q", ref)
}
