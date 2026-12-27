// Package telegram is the Telegram channel source: it indexes the documents posted in one
// channel (full history first, then what is new), grouping the parts of split releases.
package telegram

import (
	"context"
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/macklus/arrgo/internal/core"
	tg "github.com/macklus/arrgo/internal/telegram"
)

// Source indexes the documents posted in one channel. The cursor is the last message id.
type Source struct {
	ID    int64
	Label string
	Ref   string // channel reference typed by the user
	Peers *tg.Peers
	// MaxPerPoll bounds one poll (the first poll walks the full history in several polls).
	MaxPerPoll int
	// OnPack receives messages tagged #arrgo-index with a pack file (index packs).
	OnPack func(ctx context.Context, ch tg.Channel, m tg.Message)

	// SplitWait is how long the newest part of a split release may be before its release is
	// indexed (0 = 10 minutes): parts still being posted are left for the next poll, so every
	// part ends up in one item. Now is the clock (tests).
	SplitWait time.Duration
	Now       func() time.Time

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
func (s *Source) Channel(ctx context.Context) (tg.Channel, error) { return s.Peers.Resolve(ctx, s.Ref) }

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
	var msgs []tg.Message
	for len(msgs) < limit {
		page, err := s.Peers.API.History(ctx, ch, after, 100)
		if err != nil {
			if len(msgs) > 0 {
				break // keep what arrived; the next call continues from here
			}
			return nil, after, false, tg.WrapFlood(err)
		}
		if len(page) == 0 {
			break
		}
		msgs = append(msgs, page...)
		after = page[len(page)-1].ID
	}
	more := len(msgs) >= limit
	start := after
	if len(msgs) > 0 {
		start = msgs[0].ID - 1
	}
	if cut, ok := s.openSplit(msgs, more); ok {
		if cut-1 > start || !more {
			// Leave the open release (and what follows it) for the next poll.
			keep := msgs[:0]
			for _, m := range msgs {
				if m.ID < cut {
					keep = append(keep, m)
				}
			}
			msgs, more = keep, false
			after = max(cut-1, start)
		}
	}
	var docs []tg.Message
	for _, m := range msgs {
		if s.OnPack != nil && m.File != nil && tg.IsPackMessage(m) {
			s.OnPack(ctx, ch, m)
			continue
		}
		docs = append(docs, m)
	}
	return GroupItems(s.ID, ch.ID, docs), after, more, nil
}

// openSplit finds split releases that may still be getting parts: the newest part was posted
// less than SplitWait ago, or the page limit cut the read right after it. It returns the
// first message id of the earliest one.
func (s *Source) openSplit(msgs []tg.Message, pageCut bool) (int, bool) {
	wait := s.SplitWait
	if wait <= 0 {
		wait = 10 * time.Minute
	}
	now := time.Now()
	if s.Now != nil {
		now = s.Now()
	}
	type span struct {
		first, last int
		newest      time.Time
	}
	groups := map[string]*span{}
	lastDoc := 0
	for _, m := range msgs {
		if m.File == nil {
			continue
		}
		lastDoc = m.ID
		base, part := partOf(m.File.Name)
		if part == 0 {
			continue
		}
		g, ok := groups[base]
		if !ok {
			g = &span{first: m.ID}
			groups[base] = g
		}
		g.last = m.ID
		if m.Date.After(g.newest) {
			g.newest = m.Date
		}
	}
	cut := 0
	for _, g := range groups {
		if now.Sub(g.newest) < wait || (pageCut && g.last == lastDoc) {
			if cut == 0 || g.first < cut {
				cut = g.first
			}
		}
	}
	return cut, cut > 0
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
	return tg.WrapFlood(err)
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
func releaseTitle(m tg.Message) string {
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
func GroupItems(sourceID, channelID int64, msgs []tg.Message) []core.Item {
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
			m.File.Name = "file" + tg.ExtFor(m.File.MIME)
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
		g.item.Ref = core.SourceRef(tg.MessageRef(channelID, g.ids...))
		out = append(out, g.item)
	}
	return out
}
