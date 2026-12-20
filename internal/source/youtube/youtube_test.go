package youtube

import (
	"context"
	"testing"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/kit/ytdlp"
)

func TestChannelPollBackfillAndSearch(t *testing.T) {
	var targets []string
	videos := []ytdlp.Entry{{ID: "v3", Title: "Episode 3"}, {ID: "v2", Title: "Chan - Episode 2"}, {ID: "v1", Title: "Episode 1", UploadDate: "20240105"}}
	s := &Source{ID: 4, URL: "https://www.youtube.com/@Chan", Max: 50, list: func(_ context.Context, _, target string, start, end int) ([]ytdlp.Entry, error) {
		targets = append(targets, target)
		var out []ytdlp.Entry
		for i, v := range videos {
			if (start == 0 || i+1 >= start) && (end == 0 || i+1 <= end) {
				v.Channel = "Chan"
				out = append(out, v)
			}
		}
		return out, nil
	}}
	items, cur, err := s.Poll(context.Background(), "")
	if err != nil || len(items) != 3 || cur != "v3" || targets[0] != "https://www.youtube.com/@Chan/videos" {
		t.Fatalf("%+v %q %v %v", items, cur, err, targets)
	}
	if items[0].Title != "Chan - Episode 3" || items[1].Title != "Chan - Episode 2" || items[0].Ref != "ytdl+https://www.youtube.com/watch?v=v3" || items[0].GUID != "yt:v3" {
		t.Fatalf("items %+v", items)
	}
	if items[2].PublishedAt.Format("2006-01-02") != "2024-01-05" {
		t.Fatalf("date %v", items[2].PublishedAt)
	}
	videos = append([]ytdlp.Entry{{ID: "v4", Title: "Episode 4"}}, videos...)
	if items, cur, _ := s.Poll(context.Background(), cur); len(items) != 1 || cur != "v4" {
		t.Fatalf("new videos %+v %s", items, cur)
	}
	all, next, err := s.Backfill(context.Background(), "")
	if err != nil || len(all) != 4 || next != "" {
		t.Fatalf("backfill %d %q %v", len(all), next, err)
	}
	if _, err := s.Search(context.Background(), core.Query{Text: "episode"}); err != nil || targets[len(targets)-1] != "ytsearch25:episode" {
		t.Fatalf("search %v %v", err, targets)
	}
}
