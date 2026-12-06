// Package telegram será la fuente MTProto (gotd/td) con cuenta de usuario.
// Iteración 5: login, historial completo + updates push, FloodWait, detección de packs #arrgo-index.
package telegram

import (
	"context"
	"errors"

	"github.com/jpandres/arrgo/internal/core"
)

var errTODO = errors.New("telegram: no implementado (iteración 5)")

type Source struct {
	Account   string // nombre de la sesión en /config/telegram/<cuenta>.session
	ChannelID int64
}

var _ core.Source = (*Source)(nil)

func (s *Source) Name() string { return "telegram" }

// Poll: el cursor es el último msg_id indexado.
func (s *Source) Poll(ctx context.Context, cursor string) ([]core.Item, string, error) {
	return nil, cursor, errTODO
}

func (s *Source) Search(ctx context.Context, q core.Query) ([]core.Item, error) {
	return nil, errTODO
}
