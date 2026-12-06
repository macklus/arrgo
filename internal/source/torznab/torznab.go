// Package torznab será la fuente Torznab/Newznab (RSS 2.0 + extensiones).
// Iteración 2: Poll sobre ?t=search vacío, Search con t=movie / t=tvsearch, uso de fetch.Client.
package torznab

import (
	"context"
	"errors"

	"github.com/jpandres/arrgo/internal/core"
)

var errTODO = errors.New("torznab: no implementado (iteración 2)")

type Source struct {
	URL    string
	APIKey string
	Fetch  core.Fetcher
}

var _ core.Source = (*Source)(nil)

func (s *Source) Name() string { return "torznab" }

func (s *Source) Poll(ctx context.Context, cursor string) ([]core.Item, string, error) {
	return nil, cursor, errTODO
}

func (s *Source) Search(ctx context.Context, q core.Query) ([]core.Item, error) {
	return nil, errTODO
}
