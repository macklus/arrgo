// Package download elige el Downloader según el esquema del SourceRef.
// Clientes previstos: qbit (iteración 2), telegram nativo (iteración 5), sab/nzbget, http directo.
package download

import (
	"fmt"

	"github.com/jpandres/arrgo/internal/core"
)

type Router struct{ Clients []core.Downloader }

func (r *Router) For(ref core.SourceRef) (core.Downloader, error) {
	for _, c := range r.Clients {
		if c.Handles(ref) {
			return c, nil
		}
	}
	return nil, fmt.Errorf("ningún cliente acepta %q", ref)
}
