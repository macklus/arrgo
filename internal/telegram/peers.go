package telegram

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"sync"

	"github.com/macklus/arrgo/internal/core"
)

// KV stores small values (app.db settings).
type KV interface {
	Setting(ctx context.Context, key, def string) string
	SetSetting(ctx context.Context, key, value string) error
}

// Peers resolves channel references once and remembers them (resolving usernames has strict
// flood limits). Entries live in app.db: the access hash is per account and stays local.
type Peers struct {
	API   API
	Store KV

	mu   sync.Mutex
	byID map[int64]Channel
}

func (p *Peers) remember(ctx context.Context, ref string, ch Channel) {
	p.mu.Lock()
	if p.byID == nil {
		p.byID = map[int64]Channel{}
	}
	p.byID[ch.ID] = ch
	p.mu.Unlock()
	if p.Store != nil {
		b, _ := json.Marshal(ch)
		_ = p.Store.SetSetting(ctx, "tg_peer:"+ref, string(b))
		_ = p.Store.SetSetting(ctx, "tg_peer_id:"+strconv.FormatInt(ch.ID, 10), string(b))
	}
}

func (p *Peers) stored(ctx context.Context, key string) (Channel, bool) {
	var ch Channel
	if p.Store == nil {
		return ch, false
	}
	v := p.Store.Setting(ctx, key, "")
	return ch, v != "" && json.Unmarshal([]byte(v), &ch) == nil && ch.ID != 0
}

// Resolve returns the channel of a reference, from memory, app.db or Telegram.
func (p *Peers) Resolve(ctx context.Context, ref string) (Channel, error) {
	if ch, ok := p.stored(ctx, "tg_peer:"+ref); ok {
		p.mu.Lock()
		if p.byID == nil {
			p.byID = map[int64]Channel{}
		}
		p.byID[ch.ID] = ch
		p.mu.Unlock()
		return ch, nil
	}
	ch, err := p.API.Resolve(ctx, ref)
	if err != nil {
		return ch, WrapFlood(err)
	}
	p.remember(ctx, ref, ch)
	return ch, nil
}

// ByID returns a channel already seen (needed to download tg:// references).
func (p *Peers) ByID(ctx context.Context, id int64) (Channel, error) {
	p.mu.Lock()
	ch, ok := p.byID[id]
	p.mu.Unlock()
	if ok {
		return ch, nil
	}
	if ch, ok := p.stored(ctx, "tg_peer_id:"+strconv.FormatInt(id, 10)); ok {
		return ch, nil
	}
	return p.Resolve(ctx, strconv.FormatInt(id, 10))
}

// WrapFlood turns FLOOD_WAIT into core.RetryAfterError so pollers back off as asked.
func WrapFlood(err error) error {
	var fw *FloodWaitError
	if errors.As(err, &fw) {
		return &core.RetryAfterError{After: fw.Wait, Err: err}
	}
	return err
}

// IsPackMessage reports an index pack posted to the channel (#arrgo-index + .tar.zst).
func IsPackMessage(m Message) bool {
	return m.File != nil && strings.Contains(m.Text, "#arrgo-index") && strings.HasSuffix(strings.ToLower(m.File.Name), ".tar.zst")
}

// RunUpdates wakes the poller of a channel when Telegram pushes a new message.
func RunUpdates(ctx context.Context, api API, wake func(channelID int64)) {
	for {
		select {
		case <-ctx.Done():
			return
		case id, ok := <-api.Updates():
			if !ok {
				return
			}
			wake(id)
		}
	}
}
