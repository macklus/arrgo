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
	// Prefix keeps the entries of each account apart in app.db ("" for the first account,
	// which also holds the entries stored before arrgo had several accounts).
	Prefix string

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
		_ = p.Store.SetSetting(ctx, p.Prefix+"tg_peer:"+ref, string(b))
		_ = p.Store.SetSetting(ctx, p.Prefix+"tg_peer_id:"+strconv.FormatInt(ch.ID, 10), string(b))
	}
}

func (p *Peers) stored(ctx context.Context, key string) (Channel, bool) {
	var ch Channel
	if p.Store == nil {
		return ch, false
	}
	v := p.Store.Setting(ctx, p.Prefix+key, "")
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

// Known reports whether this account has already seen the channel, without asking Telegram.
func (p *Peers) Known(ctx context.Context, id int64) bool {
	p.mu.Lock()
	_, ok := p.byID[id]
	p.mu.Unlock()
	if ok {
		return true
	}
	_, ok = p.stored(ctx, "tg_peer_id:"+strconv.FormatInt(id, 10))
	return ok
}

// ForAccount makes a single account a Picker: it is every account.
func (p *Peers) ForAccount(int64) *Peers { return p }

// ForChannel makes a single account a Picker: it reads every channel.
func (p *Peers) ForChannel(context.Context, int64) *Peers { return p }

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
func RunUpdates(ctx context.Context, api interface{ Updates() <-chan int64 }, wake func(channelID int64)) {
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
