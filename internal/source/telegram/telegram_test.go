package telegram

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/macklus/arrgo/internal/core"
	tg "github.com/macklus/arrgo/internal/telegram"
)

func TestSourcePollsHistoryAndGroupsParts(t *testing.T) {
	f, peers, ch := tg.FakeChannel()
	f.Post(ch.ID, "welcome", "", nil)
	f.Post(ch.ID, "", "Dune.2021.1080p.WEB-DL-GRP.mkv", []byte("dune"))
	f.Post(ch.ID, "", "Big.Movie.2020.2160p.BluRay-GRP.7z.001", []byte("part1"))
	f.Post(ch.ID, "", "Big.Movie.2020.2160p.BluRay-GRP.7z.002", []byte("part2"))
	f.Post(ch.ID, "Arrival 2016 1080p", "video.mp4", []byte("arrival"))
	for i := 0; i < 250; i++ { // long history: several pages
		f.Post(ch.ID, "chatter", "", nil)
	}
	f.Post(ch.ID, "Blade Runner", "Blade.Runner.1982.720p.BluRay-GRP.mkv", []byte("br"))
	later := func() time.Time { return time.Now().Add(time.Hour) } // every split release complete
	s := &Source{ID: 5, Ref: "https://t.me/+AbCdEf123", Peers: peers, Now: later}
	items, cur, err := s.Poll(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	if cur != "256" || len(items) != 4 {
		t.Fatalf("cursor %s, %d items: %+v", cur, len(items), items)
	}
	if items[0].Title != "Dune.2021.1080p.WEB-DL-GRP" || items[0].Ref != "tg://1001/2" || items[0].GUID != "1001:2" || items[0].SourceID != 5 {
		t.Errorf("single file %+v", items[0])
	}
	if items[1].Title != "Big.Movie.2020.2160p.BluRay-GRP" || items[1].Ref != "tg://1001/3,4" || items[1].Size != 10 {
		t.Errorf("split release %+v", items[1])
	}
	if items[2].Title != "Arrival 2016 1080p" {
		t.Errorf("generic file name should use the caption: %+v", items[2])
	}
	// Next poll only sees what is new.
	f.Post(ch.ID, "", "Heat.1995.1080p.BluRay-GRP.mkv", []byte("heat"))
	items, cur, _ = s.Poll(context.Background(), cur)
	if len(items) != 1 || cur != "257" {
		t.Fatalf("second poll %d items, cursor %s", len(items), cur)
	}
	// The resolution was remembered (no new Resolve needed by id).
	if got, err := peers.ByID(context.Background(), ch.ID); err != nil || got.AccessHash != 99 {
		t.Fatalf("peer by id %+v %v", got, err)
	}
	if _, err := s.Search(context.Background(), core.Query{}); !errors.Is(err, core.ErrUnsupported) {
		t.Fatal("search is local only")
	}
}

func TestFloodWaitKeepsProgress(t *testing.T) {
	f, peers, ch := tg.FakeChannel()
	for i := 0; i < 150; i++ {
		f.Post(ch.ID, "", "Movie.2020.720p.WEB-DL-"+string(rune('A'+i%26))+".mkv", []byte("x"))
	}
	f.FloodAfter = 1
	s := &Source{ID: 1, Ref: "AbCdEf123", Peers: peers}
	items, cur, err := s.Poll(context.Background(), "")
	if err != nil || cur != "100" || len(items) != 100 {
		t.Fatalf("partial poll: %d items, cursor %s, err %v", len(items), cur, err)
	}
	f.History(context.Background(), ch, 0, 1) // uses the call budget: the next one floods
	_, _, err = s.Poll(context.Background(), cur)
	var ra *core.RetryAfterError
	if !errors.As(err, &ra) || ra.After != time.Second {
		t.Fatalf("flood wait should become Retry-After: %v", err)
	}
}

func TestPackMessagesAreHandedOver(t *testing.T) {
	f, peers, ch := tg.FakeChannel()
	f.Post(ch.ID, "#arrgo-index full", "index-1001-1-50.tar.zst", []byte("pack"))
	f.Post(ch.ID, "", "Movie.2020.720p.WEB-DL-GRP.mkv", []byte("m"))
	var packs []tg.Message
	s := &Source{ID: 1, Ref: "AbCdEf123", Peers: peers, OnPack: func(_ context.Context, _ tg.Channel, m tg.Message) { packs = append(packs, m) }}
	items, _, _ := s.Poll(context.Background(), "")
	if len(items) != 1 || len(packs) != 1 {
		t.Fatalf("items %d packs %d", len(items), len(packs))
	}
}

// The parts of a split release posted one after another, with a poll in between (a push
// update after the first part), still become one item.
func TestSplitReleaseWaitsForItsParts(t *testing.T) {
	f, peers, ch := tg.FakeChannel()
	f.Post(ch.ID, "", "Dune.2021.1080p.WEB-DL-GRP.mkv", []byte("dune"))
	f.Post(ch.ID, "", "Big.Movie.2020.2160p.BluRay-GRP.7z.001", []byte("part1"))
	now := time.Now()
	s := &Source{ID: 1, Ref: "AbCdEf123", Peers: peers, Now: func() time.Time { return now }}
	items, cur, err := s.Poll(context.Background(), "")
	if err != nil || len(items) != 1 || items[0].Title != "Dune.2021.1080p.WEB-DL-GRP" || cur != "1" {
		t.Fatalf("first poll: %d items, cursor %s, %v", len(items), cur, err)
	}
	f.Post(ch.ID, "", "Big.Movie.2020.2160p.BluRay-GRP.7z.002", []byte("part2"))
	items, cur, _ = s.Poll(context.Background(), cur)
	if len(items) != 0 || cur != "1" {
		t.Fatalf("parts still arriving: %d items, cursor %s", len(items), cur)
	}
	now = now.Add(11 * time.Minute)
	items, cur, _ = s.Poll(context.Background(), cur)
	if len(items) != 1 || items[0].Ref != "tg://1001/2,3" || cur != "3" {
		t.Fatalf("complete release: %+v, cursor %s", items, cur)
	}
}

// A release cut by the page limit is read whole by the next page.
func TestSplitReleaseAcrossPages(t *testing.T) {
	f, peers, ch := tg.FakeChannel()
	for i := 0; i < 99; i++ {
		f.Post(ch.ID, "chatter", "", nil)
	}
	f.Post(ch.ID, "", "Big.Movie.2020.2160p.BluRay-GRP.7z.001", []byte("part1")) // message 100
	f.Post(ch.ID, "", "Big.Movie.2020.2160p.BluRay-GRP.7z.002", []byte("part2"))
	later := func() time.Time { return time.Now().Add(time.Hour) }
	s := &Source{ID: 1, Ref: "AbCdEf123", Peers: peers, MaxPerPoll: 100, Now: later}
	items, cur, _ := s.Poll(context.Background(), "")
	if len(items) != 0 || cur != "99" {
		t.Fatalf("first page: %d items, cursor %s", len(items), cur)
	}
	items, cur, _ = s.Poll(context.Background(), cur)
	if len(items) != 1 || items[0].Ref != "tg://1001/100,101" || cur != "101" {
		t.Fatalf("next page: %+v, cursor %s", items, cur)
	}
}
