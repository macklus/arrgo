package direct

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/download"
	"github.com/macklus/arrgo/internal/kit/fetch"
)

func wait(t *testing.T, c *Client, id string) core.Progress {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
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

func TestDownloadAndResume(t *testing.T) {
	content := strings.Repeat("0123456789", 1000)
	var ranges []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ranges = append(ranges, r.Header.Get("Range"))
		http.ServeContent(w, r, "Movie.2020.1080p.WEB-DL.mkv", time.Now(), strings.NewReader(content))
	}))
	defer srv.Close()
	dir := t.TempDir()
	c := &Client{Dir: dir}
	ref := core.SourceRef(srv.URL + "/files/Movie.2020.1080p.WEB-DL.mkv")
	if !c.Handles(ref) || c.Handles("magnet:?x") {
		t.Fatal("Handles")
	}
	// A previous run left half the file.
	id := refID(string(ref))
	os.MkdirAll(filepath.Join(dir, id), 0o755)
	os.WriteFile(filepath.Join(dir, id, ".part"), []byte(content[:4000]), 0o644)
	got, err := c.Add(context.Background(), core.Release{Item: core.Item{Ref: ref}})
	if err != nil || got != id {
		t.Fatal(err)
	}
	p := wait(t, c, id)
	if !p.Done || filepath.Base(p.Path) != "Movie.2020.1080p.WEB-DL.mkv" {
		t.Fatalf("progress %+v", p)
	}
	if b, _ := os.ReadFile(p.Path); string(b) != content {
		t.Fatal("content differs after resume")
	}
	if ranges[0] != "bytes=4000-" {
		t.Fatalf("ranges %v", ranges)
	}
	// After a restart the finished download is still reported.
	c2 := &Client{Dir: dir}
	if p, _ := c2.Status(context.Background(), id); !p.Done {
		t.Fatal("restart lost the download")
	}
	if err := c2.Remove(context.Background(), id, true); err != nil {
		t.Fatal(err)
	}
	if _, err := c2.Status(context.Background(), id); err == nil {
		t.Fatal("removed download should be gone")
	}
}

func TestHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	c := &Client{Dir: t.TempDir()}
	id, _ := c.Add(context.Background(), core.Release{Item: core.Item{Ref: core.SourceRef(srv.URL + "/x.mkv")}})
	if p := wait(t, c, id); !p.Failed {
		t.Fatalf("404 should fail: %+v", p)
	}
}

// A connection cut in the middle is resumed, never taken as the whole file; a file name
// that would leave the folder is not used.
func TestCutConnectionAndUnsafeName(t *testing.T) {
	content := strings.Repeat("abcdefghij", 1000)
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Header().Set("Content-Disposition", `attachment; filename=".."`)
		if calls == 1 {
			w.Header().Set("Content-Length", strconv.Itoa(len(content)))
			w.Write([]byte(content[:3000]))
			w.(http.Flusher).Flush()
			panic(http.ErrAbortHandler)
		}
		http.ServeContent(w, r, "", time.Now(), strings.NewReader(content))
	}))
	defer srv.Close()
	dir := t.TempDir()
	c := &Client{Dir: dir, Fetch: &fetch.Client{Plain: http.DefaultClient}}
	id, err := c.Add(context.Background(), core.Release{Item: core.Item{Ref: core.SourceRef(srv.URL + "/get")}})
	if err != nil {
		t.Fatal(err)
	}
	p := wait(t, c, id)
	if !p.Done || filepath.Dir(p.Path) != filepath.Join(dir, id) || filepath.Base(p.Path) != "get" {
		t.Fatalf("progress %+v", p)
	}
	if b, _ := os.ReadFile(p.Path); string(b) != content {
		t.Fatalf("content: %d bytes", len(b))
	}
	for _, n := range []string{"..", ".", "/", "", ".hidden", "a\x00b"} {
		if download.SafeFileName(n) != "" {
			t.Errorf("SafeFileName(%q) accepted", n)
		}
	}
}

// A download larger than the limit fails instead of filling the disk, announced or not.
func TestDownloadLimit(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/chunked.mkv" {
			w.(http.Flusher).Flush() // no Content-Length
		}
		w.Write([]byte(strings.Repeat("x", 4096)))
	}))
	defer srv.Close()
	for _, p := range []string{"/sized.mkv", "/chunked.mkv"} {
		c := &Client{Dir: t.TempDir(), MaxBytes: 1000}
		id, _ := c.Add(context.Background(), core.Release{Item: core.Item{Ref: core.SourceRef(srv.URL + p)}})
		if got := wait(t, c, id); !got.Failed || !strings.Contains(got.Message, "limit") {
			t.Fatalf("%s: %+v", p, got)
		}
	}
}
