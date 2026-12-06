// Package torznab will be the Torznab/Newznab source (RSS 2.0 + extensions).
// Iteration 2: Poll over an empty ?t=search, Search with t=movie / t=tvsearch, through fetch.Client.
package torznab

import (
	"context"
	"errors"

	"github.com/macklus/arrgo/internal/core"
)

var errTODO = errors.New("torznab: not implemented (iteration 2)")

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
