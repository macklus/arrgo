// Package youtube is the YouTube source: it indexes the videos of a channel or playlist (all
// of them with Load all, then what is new) and searches YouTube on demand. Listings come from
// yt-dlp; the videos are downloaded by the youtube download module.
package youtube

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/kit/ytdlp"
)

// RefPrefix marks references downloaded with yt-dlp: "ytdl+https://www.youtube.com/watch?v=ID".
const RefPrefix = "ytdl+"

// Source reads one channel or playlist, or only searches (URL empty).
type Source struct {
	ID    int64
	Label string
	URL   string // https://www.youtube.com/@channel, a /playlist?list=… or "" for search only
	Max   int    // videos read per poll (newest first)
	Tools string
	// list replaces yt-dlp in tests.
	list func(ctx context.Context, tools, target string, start, end int) ([]ytdlp.Entry, error)
}

var (
	_ core.Source     = (*Source)(nil)
	_ core.Backfiller = (*Source)(nil)
)

func (s *Source) Name() string {
	if s.Label != "" {
		return s.Label
	}
	return "youtube"
}

func (s *Source) lister() func(context.Context, string, string, int, int) ([]ytdlp.Entry, error) {
	if s.list != nil {
		return s.list
	}
	return ytdlp.List
}

// target is the channel's videos tab for a channel address (its root lists tabs, not videos).
func (s *Source) target() string {
	u := strings.TrimRight(s.URL, "/")
	if (strings.Contains(u, "/@") || strings.Contains(u, "/channel/") || strings.Contains(u, "/c/")) &&
		!strings.HasSuffix(u, "/videos") && !strings.HasSuffix(u, "/streams") && !strings.HasSuffix(u, "/shorts") {
		return u + "/videos"
	}
	return u
}

// Poll reads the newest videos, down to the newest one already seen (the cursor).
func (s *Source) Poll(ctx context.Context, cursor string) ([]core.Item, string, error) {
	if s.URL == "" {
		return nil, cursor, nil
	}
	entries, err := s.lister()(ctx, s.Tools, s.target(), 1, max(s.Max, 1))
	if err != nil {
		return nil, cursor, err
	}
	var out []core.Item
	for _, e := range entries {
		if e.ID == cursor {
			break
		}
		out = append(out, s.item(e))
	}
	next := cursor
	if len(entries) > 0 {
		next = entries[0].ID
	}
	return out, next, nil
}

const page = 200

// Backfill reads the whole channel, a page of videos at a time (Load all).
func (s *Source) Backfill(ctx context.Context, token string) ([]core.Item, string, error) {
	if s.URL == "" {
		return nil, "", nil
	}
	start, _ := strconv.Atoi(token)
	start = max(start, 1)
	entries, err := s.lister()(ctx, s.Tools, s.target(), start, start+page-1)
	if err != nil {
		return nil, token, err
	}
	out := make([]core.Item, 0, len(entries))
	for _, e := range entries {
		out = append(out, s.item(e))
	}
	if len(entries) < page {
		return out, "", nil
	}
	return out, strconv.Itoa(start + page), nil
}

// Search searches YouTube.
func (s *Source) Search(ctx context.Context, q core.Query) ([]core.Item, error) {
	if strings.TrimSpace(q.Text) == "" {
		return nil, nil
	}
	entries, err := s.lister()(ctx, s.Tools, "ytsearch25:"+q.Text, 0, 0)
	if err != nil {
		return nil, err
	}
	out := make([]core.Item, 0, len(entries))
	for _, e := range entries {
		out = append(out, s.item(e))
	}
	return out, nil
}

// Test checks that yt-dlp runs and reads the channel.
func (s *Source) Test(ctx context.Context) error {
	if _, err := ytdlp.Binary(s.Tools); err != nil && s.list == nil {
		return err
	}
	if s.URL == "" {
		return nil
	}
	entries, err := s.lister()(ctx, s.Tools, s.target(), 1, 1)
	if err != nil {
		return err
	}
	if len(entries) == 0 {
		return errors.New("no videos found at that address")
	}
	return nil
}

func (s *Source) item(e ytdlp.Entry) core.Item {
	watch := "https://www.youtube.com/watch?v=" + e.ID
	title := strings.TrimSpace(e.Title)
	if ch := firstNonEmpty(e.Channel, e.Uploader); ch != "" && !strings.Contains(strings.ToLower(title), strings.ToLower(ch)) {
		title = ch + " - " + title
	}
	published := e.Uploaded()
	if published.IsZero() {
		published = time.Now()
	}
	return core.Item{SourceID: s.ID, GUID: "yt:" + e.ID, Title: title, Size: e.Size, PublishedAt: published,
		Ref: core.SourceRef(RefPrefix + watch), InfoURL: watch}
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return ""
}
