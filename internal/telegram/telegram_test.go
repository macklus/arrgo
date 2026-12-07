package telegram

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/macklus/arrgo/internal/core"
)

type memKV struct {
	mu sync.Mutex
	m  map[string]string
}

func (k *memKV) Setting(_ context.Context, key, def string) string {
	k.mu.Lock()
	defer k.mu.Unlock()
	if v, ok := k.m[key]; ok {
		return v
	}
	return def
}
func (k *memKV) SetSetting(_ context.Context, key, v string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.m[key] = v
	return nil
}

func TestParseRefs(t *testing.T) {
	cases := map[string]RefKind{
		"@moviesbin": RefUsername, "moviesbin": RefUsername, "https://t.me/moviesbin": RefUsername,
		"https://t.me/+AbCdEf123": RefInvite, "t.me/joinchat/AbCdEf": RefInvite, "-1001234567890": RefID, "x": RefInvalid,
	}
	for in, want := range cases {
		if k, _ := ParseChannelRef(in); k != want {
			t.Errorf("%s → %v, want %v", in, k, want)
		}
	}
	for in, want := range map[string]string{
		"-1001234567890": "1234567890",
		"https://web.telegram.org/a/#-100224123456": "224123456",
		"https://web.telegram.org/k/#-224123456":    "224123456",
		"https://t.me/c/224123456/42":               "224123456",
	} {
		if k, v := ParseChannelRef(in); k != RefID || v != want {
			t.Errorf("%s → %v %s, want id %s", in, k, v, want)
		}
	}
	if k, v := ParseChannelRef("https://web.telegram.org/a/#@somechannel"); k != RefUsername || v != "somechannel" {
		t.Errorf("web username → %v %s", k, v)
	}
	ch, ids, err := ParseMessageRef(MessageRef(42, 7, 8))
	if err != nil || ch != 42 || len(ids) != 2 || ids[1] != 8 {
		t.Fatalf("%d %v %v", ch, ids, err)
	}
	if _, _, err := ParseMessageRef("magnet:?x"); err == nil {
		t.Fatal("not a tg ref")
	}
}

func setup(t *testing.T) (*Fake, *Peers, Channel) {
	f := NewFake()
	f.Authorize()
	ch := Channel{ID: 1001, AccessHash: 99, Title: "Private movies"}
	f.AddChannel(ch, "AbCdEf123")
	return f, &Peers{API: f, Store: &memKV{m: map[string]string{}}}, ch
}

func TestSourcePollsHistoryAndGroupsParts(t *testing.T) {
	f, peers, ch := setup(t)
	f.Post(ch.ID, "welcome", "", nil)
	f.Post(ch.ID, "", "Dune.2021.1080p.WEB-DL-GRP.mkv", []byte("dune"))
	f.Post(ch.ID, "", "Big.Movie.2020.2160p.BluRay-GRP.7z.001", []byte("part1"))
	f.Post(ch.ID, "", "Big.Movie.2020.2160p.BluRay-GRP.7z.002", []byte("part2"))
	f.Post(ch.ID, "Arrival 2016 1080p", "video.mp4", []byte("arrival"))
	for i := 0; i < 250; i++ { // long history: several pages
		f.Post(ch.ID, "chatter", "", nil)
	}
	f.Post(ch.ID, "Blade Runner", "Blade.Runner.1982.720p.BluRay-GRP.mkv", []byte("br"))
	s := &Source{ID: 5, Ref: "https://t.me/+AbCdEf123", Peers: peers}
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
	f, peers, ch := setup(t)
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
	f, peers, ch := setup(t)
	f.Post(ch.ID, "#arrgo-index full", "index-1001-1-50.tar.zst", []byte("pack"))
	f.Post(ch.ID, "", "Movie.2020.720p.WEB-DL-GRP.mkv", []byte("m"))
	var packs []Message
	s := &Source{ID: 1, Ref: "AbCdEf123", Peers: peers, OnPack: func(_ context.Context, _ Channel, m Message) { packs = append(packs, m) }}
	items, _, _ := s.Poll(context.Background(), "")
	if len(items) != 1 || len(packs) != 1 {
		t.Fatalf("items %d packs %d", len(items), len(packs))
	}
}

func TestDownloaderMultiPartAndResume(t *testing.T) {
	f, peers, ch := setup(t)
	peers.Resolve(context.Background(), "AbCdEf123")
	f.Post(ch.ID, "", "Big.Movie.7z.001", []byte("first-part"))
	f.Post(ch.ID, "", "Big.Movie.7z.002", []byte("second"))
	dir := t.TempDir()
	d := &Downloader{Peers: peers, Dir: dir}
	ref := core.SourceRef(MessageRef(ch.ID, 1, 2))
	if !d.Handles(ref) || d.Handles("magnet:?") {
		t.Fatal("Handles")
	}
	// A previous run left half of the first part.
	os.MkdirAll(filepath.Join(dir, "1001_1"), 0o755)
	os.WriteFile(filepath.Join(dir, "1001_1", "Big.Movie.7z.001.part"), []byte("first"), 0o644)
	id, err := d.Add(context.Background(), core.Release{Item: core.Item{Ref: ref}})
	if err != nil {
		t.Fatal(err)
	}
	var p core.Progress
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		p, _ = d.Status(context.Background(), id)
		if p.Done || p.Failed {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !p.Done || p.Path != filepath.Join(dir, "1001_1") {
		t.Fatalf("progress %+v", p)
	}
	b1, _ := os.ReadFile(filepath.Join(dir, "1001_1", "Big.Movie.7z.001"))
	b2, _ := os.ReadFile(filepath.Join(dir, "1001_1", "Big.Movie.7z.002"))
	if string(b1) != "first-part" || string(b2) != "second" {
		t.Fatalf("contents %q %q", b1, b2)
	}
	// Another process sees it finished.
	d2 := &Downloader{Peers: peers, Dir: dir}
	if p, _ := d2.Status(context.Background(), id); !p.Done {
		t.Fatal("finished download lost after restart")
	}
	f.LogOut(context.Background())
	if _, err := d.Add(context.Background(), core.Release{Item: core.Item{Ref: ref}}); !errors.Is(err, ErrNotAuthorized) {
		t.Fatalf("logged out account: %v", err)
	}
}

func TestLoginFlowWith2FA(t *testing.T) {
	f := NewFake()
	f.Password2FA = "secret"
	ctx := context.Background()
	hash, _ := f.SendCode(ctx, "+34600000000")
	if err := f.SignIn(ctx, "+34600000000", "12345", hash); !errors.Is(err, ErrPasswordNeeded) {
		t.Fatalf("expected 2FA: %v", err)
	}
	if err := f.Password(ctx, "secret"); err != nil {
		t.Fatal(err)
	}
	if name, err := f.Self(ctx); err != nil || !strings.Contains(name, "Test") {
		t.Fatalf("self %q %v", name, err)
	}
}
