package telegram

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/macklus/arrgo/internal/core"
	tg "github.com/macklus/arrgo/internal/telegram"
)

func TestDownloaderMultiPartAndResume(t *testing.T) {
	f, peers, ch := tg.FakeChannel()
	peers.Resolve(context.Background(), "AbCdEf123")
	f.Post(ch.ID, "", "Big.Movie.7z.001", []byte("first-part"))
	f.Post(ch.ID, "", "Big.Movie.7z.002", []byte("second"))
	dir := t.TempDir()
	d := &Downloader{Peers: peers, Dir: dir}
	ref := core.SourceRef(tg.MessageRef(ch.ID, 1, 2))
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
	if _, err := d.Add(context.Background(), core.Release{Item: core.Item{Ref: ref}}); !errors.Is(err, tg.ErrNotAuthorized) {
		t.Fatalf("logged out account: %v", err)
	}
}

func waitDone(t *testing.T, d *Downloader, id string, seen func(core.Progress)) core.Progress {
	t.Helper()
	var p core.Progress
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		p, _ = d.Status(context.Background(), id)
		if seen != nil {
			seen(p)
		}
		if p.Done || p.Failed {
			return p
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("not finished: %+v", p)
	return p
}

// A video posted without a file name is saved with the extension of its MIME type, so the
// import recognises it.
func TestNamelessVideoKeepsItsExtension(t *testing.T) {
	f, peers, ch := tg.FakeChannel()
	peers.Resolve(context.Background(), "AbCdEf123")
	id := f.Post(ch.ID, "Arrival 2016 1080p", "x", []byte("video"))
	f.Msgs[ch.ID][id-1].File.Name, f.Msgs[ch.ID][id-1].File.MIME = "", "video/x-matroska"
	dir := t.TempDir()
	d := &Downloader{Peers: peers, Dir: dir}
	ref, err := d.Add(context.Background(), core.Release{Item: core.Item{Ref: core.SourceRef(tg.MessageRef(ch.ID, id))}})
	if err != nil {
		t.Fatal(err)
	}
	if p := waitDone(t, d, ref, nil); !p.Done {
		t.Fatalf("%+v", p)
	}
	if _, err := os.Stat(filepath.Join(dir, ref, "message-1.mkv")); err != nil {
		t.Fatal(err)
	}
}

// Network errors are retried (the job shows why it waits) instead of failing; a message
// that is gone fails.
func TestTransientErrorsAreRetried(t *testing.T) {
	f, peers, ch := tg.FakeChannel()
	peers.Resolve(context.Background(), "AbCdEf123")
	f.Post(ch.ID, "", "Heat.1995.1080p.BluRay-GRP.mkv", []byte("heat"))
	var calls atomic.Int32
	f.DownloadErr = func(int) error {
		if calls.Add(1) <= 2 {
			return errors.New("connection reset by peer")
		}
		return nil
	}
	dir := t.TempDir()
	d := &Downloader{Peers: peers, Dir: dir, Backoff: []time.Duration{20 * time.Millisecond}}
	ref, err := d.Add(context.Background(), core.Release{Item: core.Item{Ref: core.SourceRef(tg.MessageRef(ch.ID, 1))}})
	if err != nil {
		t.Fatal(err)
	}
	waited := false
	p := waitDone(t, d, ref, func(p core.Progress) {
		if p.Waiting && strings.Contains(p.Message, "connection reset") {
			waited = true
		}
	})
	if !p.Done || !waited || calls.Load() != 3 {
		t.Fatalf("progress %+v, waited %v, calls %d", p, waited, calls.Load())
	}

	// Gone from the channel: no retry can help.
	d2 := &Downloader{Peers: peers, Dir: t.TempDir(), Backoff: []time.Duration{time.Hour}}
	ref, err = d2.Add(context.Background(), core.Release{Item: core.Item{Ref: core.SourceRef(tg.MessageRef(ch.ID, 1, 7))}})
	if err != nil {
		t.Fatal(err)
	}
	if p := waitDone(t, d2, ref, nil); !p.Failed || !strings.Contains(p.Message, "gone") {
		t.Fatalf("gone message: %+v", p)
	}
}

// A resume starts where the complete part of the file ends (its mark), rounded down to a
// block; a part without a mark starts over.
func TestResumeFromTheCompletePart(t *testing.T) {
	f, peers, ch := tg.FakeChannel()
	peers.Resolve(context.Background(), "AbCdEf123")
	data := make([]byte, 3*tg.PartSize)
	f.Post(ch.ID, "", "Big.mkv", data)
	f.Post(ch.ID, "", "Other.mkv", data)
	dir := t.TempDir()
	folder := filepath.Join(dir, "1001_1")
	os.MkdirAll(folder, 0o755)
	part := filepath.Join(folder, "Big.mkv.part")
	os.WriteFile(part, make([]byte, 2*tg.PartSize+100), 0o644)
	tg.SaveMark(part, tg.PartSize+300)                                                      // blocks after the first one may be holes
	os.WriteFile(filepath.Join(folder, "Other.mkv.part"), make([]byte, tg.PartSize), 0o644) // no mark
	d := &Downloader{Peers: peers, Dir: dir}
	ref, err := d.Add(context.Background(), core.Release{Item: core.Item{Ref: core.SourceRef(tg.MessageRef(ch.ID, 1, 2))}})
	if err != nil {
		t.Fatal(err)
	}
	if p := waitDone(t, d, ref, nil); !p.Done {
		t.Fatalf("%+v", p)
	}
	if len(f.Offsets) != 2 || f.Offsets[0] != tg.PartSize || f.Offsets[1] != 0 {
		t.Fatalf("offsets %v", f.Offsets)
	}
	if _, err := os.Stat(part + ".ok"); !os.IsNotExist(err) {
		t.Fatal("the mark of a finished file stays")
	}
}

// Only Max downloads run at once; the others wait without failing or stalling.
func TestDownloadsQueue(t *testing.T) {
	f, peers, ch := tg.FakeChannel()
	peers.Resolve(context.Background(), "AbCdEf123")
	f.Post(ch.ID, "", "A.mkv", []byte("a"))
	f.Post(ch.ID, "", "B.mkv", []byte("b"))
	release := make(chan struct{})
	f.DownloadErr = func(id int) error {
		if id == 1 {
			<-release
		}
		return nil
	}
	d := &Downloader{Peers: peers, Dir: t.TempDir(), Max: 1}
	a, _ := d.Add(context.Background(), core.Release{Item: core.Item{Ref: core.SourceRef(tg.MessageRef(ch.ID, 1))}})
	time.Sleep(20 * time.Millisecond)
	b, _ := d.Add(context.Background(), core.Release{Item: core.Item{Ref: core.SourceRef(tg.MessageRef(ch.ID, 2))}})
	time.Sleep(20 * time.Millisecond)
	if p, _ := d.Status(context.Background(), b); !p.Waiting || p.Done || !strings.Contains(p.Message, "another Telegram download") {
		t.Fatalf("second download %+v", p)
	}
	close(release)
	if p := waitDone(t, d, a, nil); !p.Done {
		t.Fatal(p)
	}
	if p := waitDone(t, d, b, nil); !p.Done {
		t.Fatal(p)
	}
}
