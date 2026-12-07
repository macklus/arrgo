package telegram

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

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
		return ch, wrapFlood(err)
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

// wrapFlood turns FLOOD_WAIT into core.RetryAfterError so pollers back off as asked.
func wrapFlood(err error) error {
	var fw *FloodWaitError
	if errors.As(err, &fw) {
		return &core.RetryAfterError{After: fw.Wait, Err: err}
	}
	return err
}

// Source indexes the documents posted in one channel. The cursor is the last message id.
type Source struct {
	ID    int64
	Label string
	Ref   string // channel reference typed by the user
	Peers *Peers
	// MaxPerPoll bounds one poll (the first poll walks the full history in several polls).
	MaxPerPoll int
	// OnPack receives messages tagged #arrgo-index with a pack file (index packs).
	OnPack func(ctx context.Context, ch Channel, m Message)

	more atomic.Bool // the last poll stopped at MaxPerPoll: history is left
}

// HasMore reports history left after the last poll, so the indexer polls again soon.
func (s *Source) HasMore() bool { return s.more.Load() }

var (
	_ core.Source     = (*Source)(nil)
	_ core.Backfiller = (*Source)(nil)
)

func (s *Source) Name() string {
	if s.Label != "" {
		return s.Label
	}
	return "telegram"
}

// Channel resolves the source's channel.
func (s *Source) Channel(ctx context.Context) (Channel, error) { return s.Peers.Resolve(ctx, s.Ref) }

// Poll returns the releases posted after the cursor, oldest first.
func (s *Source) Poll(ctx context.Context, cursor string) ([]core.Item, string, error) {
	after, _ := strconv.Atoi(cursor)
	items, last, more, err := s.read(ctx, after)
	s.more.Store(more)
	if err != nil {
		return nil, cursor, err
	}
	return items, strconv.Itoa(last), nil
}

// Backfill reads the whole history of the channel from its first message, a page of up
// to MaxPerPoll messages per call; the token is the last message id read.
func (s *Source) Backfill(ctx context.Context, token string) ([]core.Item, string, error) {
	after, _ := strconv.Atoi(token)
	items, last, more, err := s.read(ctx, after)
	if err != nil {
		return nil, token, err
	}
	if !more {
		return items, "", nil
	}
	return items, strconv.Itoa(last), nil
}

// read returns the releases after a message id, the last id read and whether the page
// limit stopped it before the end.
func (s *Source) read(ctx context.Context, after int) ([]core.Item, int, bool, error) {
	ch, err := s.Channel(ctx)
	if err != nil {
		return nil, after, false, err
	}
	limit := s.MaxPerPoll
	if limit <= 0 {
		limit = 2000
	}
	var msgs []Message
	for len(msgs) < limit {
		page, err := s.Peers.API.History(ctx, ch, after, 100)
		if err != nil {
			if len(msgs) > 0 {
				break // keep what arrived; the next call continues from here
			}
			return nil, after, false, wrapFlood(err)
		}
		if len(page) == 0 {
			break
		}
		msgs = append(msgs, page...)
		after = page[len(page)-1].ID
	}
	var docs []Message
	for _, m := range msgs {
		if s.OnPack != nil && m.File != nil && IsPackMessage(m) {
			s.OnPack(ctx, ch, m)
			continue
		}
		docs = append(docs, m)
	}
	return GroupItems(s.ID, ch.ID, docs), after, len(msgs) >= limit, nil
}

// Search is not supported: channels are indexed whole and searched locally.
func (s *Source) Search(context.Context, core.Query) ([]core.Item, error) {
	return nil, core.ErrUnsupported
}

// Test resolves the channel and reads its last messages.
func (s *Source) Test(ctx context.Context) error {
	ch, err := s.Channel(ctx)
	if err != nil {
		return err
	}
	_, err = s.Peers.API.History(ctx, ch, 0, 1)
	return wrapFlood(err)
}

// IsPackMessage reports an index pack posted to the channel (#arrgo-index + .tar.zst).
func IsPackMessage(m Message) bool {
	return m.File != nil && strings.Contains(m.Text, "#arrgo-index") && strings.HasSuffix(strings.ToLower(m.File.Name), ".tar.zst")
}

var (
	rePart7z  = regexp.MustCompile(`(?i)^(.+)\.(7z|zip|rar|mkv|mp4)\.(\d{3})$`)
	rePartRar = regexp.MustCompile(`(?i)^(.+)\.part(\d+)\.rar$`)
	reGeneric = regexp.MustCompile(`(?i)^(video|file|document|movie|untitled)?[\s_-]*\d*$`)
)

// partOf returns the release name and part number of split files (1 for the first part).
// Files that are not split return their name without extension and 0.
func partOf(name string) (string, int) {
	if m := rePart7z.FindStringSubmatch(name); m != nil {
		n, _ := strconv.Atoi(m[3])
		return m[1], n
	}
	if m := rePartRar.FindStringSubmatch(name); m != nil {
		n, _ := strconv.Atoi(m[2])
		return m[1], n
	}
	return strings.TrimSuffix(name, filepath.Ext(name)), 0
}

// releaseTitle picks the release name of a document: the file name, or the caption when
// the file name says nothing ("video.mp4").
func releaseTitle(m Message) string {
	name := m.File.Name
	base, _ := partOf(name)
	if base == "" || reGeneric.MatchString(base) {
		if line := strings.TrimSpace(strings.SplitN(m.Text, "\n", 2)[0]); line != "" {
			return line
		}
	}
	return base
}

// GroupItems turns documents into items; the parts of a split release (.7z.001, .partN.rar)
// become one item whose reference lists every message.
func GroupItems(sourceID, channelID int64, msgs []Message) []core.Item {
	type group struct {
		item core.Item
		ids  []int
	}
	var order []string
	groups := map[string]*group{}
	for _, m := range msgs {
		if m.File == nil {
			continue
		}
		if m.File.Name == "" {
			ext := ".bin"
			if exts, _ := mime.ExtensionsByType(m.File.MIME); len(exts) > 0 {
				ext = exts[0]
			}
			m.File.Name = "file" + ext
		}
		base, part := partOf(m.File.Name)
		key := strconv.Itoa(m.ID)
		if part > 0 {
			key = "split:" + base
		}
		g, ok := groups[key]
		if !ok {
			title := releaseTitle(m)
			g = &group{item: core.Item{SourceID: sourceID, Title: title, PublishedAt: m.Date, InfoURL: ""}}
			groups[key] = g
			order = append(order, key)
		}
		g.ids = append(g.ids, m.ID)
		g.item.Size += m.File.Size
	}
	out := make([]core.Item, 0, len(order))
	for _, k := range order {
		g := groups[k]
		g.item.GUID = fmt.Sprintf("%d:%d", channelID, g.ids[0])
		g.item.Ref = core.SourceRef(MessageRef(channelID, g.ids...))
		out = append(out, g.item)
	}
	return out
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
