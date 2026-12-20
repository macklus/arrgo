package youtube

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/macklus/arrgo/internal/core"
)

// fakeYTDLP writes progress lines and the video file where yt-dlp would.
func fakeYTDLP(fail bool) func(ctx context.Context, bin string, args ...string) *exec.Cmd {
	return func(ctx context.Context, _ string, args ...string) *exec.Cmd {
		var out string
		for i, a := range args {
			if a == "--output" {
				out = args[i+1]
			}
		}
		file := strings.NewReplacer("%(title)s", "My Video", "%(id)s", "abc123", "%(ext)s", "mkv").Replace(out)
		script := "echo 'arrgo  50.0%'; echo 'arrgo 100.0%'; echo 'arrgo  10.0%'; echo 'arrgo 100.0%'; echo video > '" + file + "'"
		if fail {
			script = "echo 'ERROR: Video unavailable' >&2; exit 1"
		}
		return exec.CommandContext(ctx, "sh", "-c", script)
	}
}

func wait(t *testing.T, c *Client, id string) core.Progress {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		p, err := c.Status(context.Background(), id)
		if err != nil {
			t.Fatal(err)
		}
		if p.Done || p.Failed {
			return p
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("download did not finish")
	return core.Progress{}
}

func TestDownload(t *testing.T) {
	dir := t.TempDir()
	c := &Client{Dir: dir, command: fakeYTDLP(false)}
	ref := core.SourceRef("ytdl+https://www.youtube.com/watch?v=abc123")
	if !c.Handles(ref) || c.Handles("https://example.com/file.mkv") {
		t.Fatal("Handles")
	}
	id, err := c.Add(context.Background(), core.Release{Item: core.Item{Ref: ref}})
	if err != nil {
		t.Fatal(err)
	}
	p := wait(t, c, id)
	if !p.Done || p.Path != filepath.Join(dir, id) {
		t.Fatalf("progress %+v", p)
	}
	if b, err := os.ReadFile(filepath.Join(dir, id, "My Video [abc123].mkv")); err != nil || string(b) != "video\n" {
		t.Fatalf("file %q %v", b, err)
	}
	if u, _ := os.ReadFile(filepath.Join(dir, id, ".url")); string(u) != "https://www.youtube.com/watch?v=abc123" {
		t.Fatalf("url %q", u)
	}
	// After a restart the finished download is still seen.
	if p, _ := (&Client{Dir: dir}).Status(context.Background(), id); !p.Done {
		t.Fatal("finished download lost")
	}
}

func TestDownloadFailure(t *testing.T) {
	c := &Client{Dir: t.TempDir(), command: fakeYTDLP(true)}
	id, _ := c.Add(context.Background(), core.Release{Item: core.Item{Ref: "ytdl+https://www.youtube.com/watch?v=gone"}})
	if p := wait(t, c, id); !p.Failed || !strings.Contains(p.Message, "Video unavailable") {
		t.Fatalf("progress %+v", p)
	}
}

func TestReadProgressTwoStreams(t *testing.T) {
	var got []float64
	readProgress(strings.NewReader("arrgo  50.0%\nother line\narrgo 100.0%\narrgo   0.0%\narrgo 100.0%\n"), func(p float64) { got = append(got, p) })
	if len(got) != 4 || got[0] != 25 || got[1] != 50 || got[2] != 50 || got[3] != 99 {
		t.Fatalf("%v", got)
	}
}
