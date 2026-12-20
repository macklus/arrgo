package telegram

import (
	"context"
	"errors"
	"os"
	"path/filepath"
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
