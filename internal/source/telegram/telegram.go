// Package telegram will be the MTProto source (gotd/td) with a user account.
// Iteration 5: login, full history + push updates, FloodWait, #arrgo-index pack detection.
package telegram

import (
	"context"
	"errors"

	"github.com/macklus/arrgo/internal/core"
)

var errTODO = errors.New("telegram: not implemented (iteration 5)")

type Source struct {
	Account   string // session name in /config/telegram/<account>.session
	ChannelID int64
}

var _ core.Source = (*Source)(nil)

func (s *Source) Name() string { return "telegram" }

// Poll: the cursor is the last indexed msg_id.
func (s *Source) Poll(ctx context.Context, cursor string) ([]core.Item, string, error) {
	return nil, cursor, errTODO
}

func (s *Source) Search(ctx context.Context, q core.Query) ([]core.Item, error) {
	return nil, errTODO
}
