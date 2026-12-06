//go:build integration

// Package integration holds the tests that run against the services of docker-compose.yml
// (make it). They read the service URLs from ARRGO_IT_* variables and skip without them.
package integration

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
)

func env(t *testing.T, key string) string {
	t.Helper()
	v := os.Getenv(key)
	if v == "" {
		t.Skipf("%s not set: run with make it", key)
	}
	return v
}

func randName(prefix string) string {
	b := make([]byte, 4)
	rand.Read(b)
	return prefix + hex.EncodeToString(b)
}

// makeVideo writes a small but real video file (ffmpeg) or random bytes when ffmpeg is missing.
func makeVideo(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := exec.LookPath("ffmpeg"); err == nil {
		cmd := exec.Command("ffmpeg", "-loglevel", "error", "-y", "-f", "lavfi", "-i", "testsrc=duration=3:size=1920x1080:rate=10",
			"-c:v", "libx264", "-pix_fmt", "yuv420p", path)
		if out, err := cmd.CombinedOutput(); err == nil {
			return
		} else {
			t.Logf("ffmpeg failed, writing random bytes: %v %s", err, out)
		}
	}
	b := make([]byte, 256<<10)
	rand.Read(b)
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

// bencode encodes strings, ints, []any and map[string]any.
func bencode(v any) []byte {
	var b bytes.Buffer
	var enc func(v any)
	enc = func(v any) {
		switch x := v.(type) {
		case string:
			fmt.Fprintf(&b, "%d:%s", len(x), x)
		case []byte:
			fmt.Fprintf(&b, "%d:", len(x))
			b.Write(x)
		case int:
			fmt.Fprintf(&b, "i%de", x)
		case int64:
			fmt.Fprintf(&b, "i%de", x)
		case []any:
			b.WriteByte('l')
			for _, e := range x {
				enc(e)
			}
			b.WriteByte('e')
		case map[string]any:
			keys := make([]string, 0, len(x))
			for k := range x {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			b.WriteByte('d')
			for _, k := range keys {
				enc(k)
				enc(x[k])
			}
			b.WriteByte('e')
		}
	}
	enc(v)
	return b.Bytes()
}

// makeTorrent builds a single-file .torrent for path.
func makeTorrent(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	const pieceLen = 16384
	var pieces []byte
	for i := 0; i < len(data); i += pieceLen {
		h := sha1.Sum(data[i:min(i+pieceLen, len(data))])
		pieces = append(pieces, h[:]...)
	}
	return bencode(map[string]any{
		"announce": "http://127.0.0.1:1/announce",
		"info":     map[string]any{"name": filepath.Base(path), "length": len(data), "piece length": pieceLen, "pieces": pieces},
	})
}

// waitFor retries fn until it returns true or the timeout passes.
func waitFor(t *testing.T, timeout time.Duration, what string, fn func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if fn() {
			return
		}
		time.Sleep(time.Second)
	}
	t.Fatalf("timed out waiting for %s", what)
}

var jellyfinScanned sync.Once

// jellyfinToken completes the first-run wizard when needed, makes sure a movie library on
// /data/media/movies exists and returns an access token.
func jellyfinToken(t *testing.T, base string) string {
	t.Helper()
	ctx := context.Background()
	do := func(method, path, token string, body any) (int, []byte) {
		var r io.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			r = bytes.NewReader(b)
		}
		req, _ := http.NewRequestWithContext(ctx, method, base+path, r)
		req.Header.Set("Content-Type", "application/json")
		auth := `MediaBrowser Client="arrgo-it", Device="it", DeviceId="arrgo-it", Version="1"`
		if token != "" {
			auth += `, Token="` + token + `"`
		}
		req.Header.Set("Authorization", auth)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return 0, nil
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, b
	}
	waitFor(t, 3*time.Minute, "jellyfin to start", func() bool {
		code, _ := do("GET", "/System/Info/Public", "", nil)
		return code == 200
	})
	var info struct {
		StartupWizardCompleted bool
	}
	_, b := do("GET", "/System/Info/Public", "", nil)
	json.Unmarshal(b, &info)
	if !info.StartupWizardCompleted {
		do("POST", "/Startup/Configuration", "", map[string]string{"UICulture": "en-US", "MetadataCountryCode": "US", "PreferredMetadataLanguage": "en"})
		do("GET", "/Startup/User", "", nil)
		do("POST", "/Startup/User", "", map[string]string{"Name": "arrgo", "Password": "arrgo-it-password"})
		do("POST", "/Startup/RemoteAccess", "", map[string]bool{"EnableRemoteAccess": true, "EnableAutomaticPortMapping": false})
		if code, b := do("POST", "/Startup/Complete", "", nil); code >= 400 {
			t.Fatalf("jellyfin wizard: %d %s", code, b)
		}
	}
	var auth struct{ AccessToken string }
	waitFor(t, time.Minute, "jellyfin login", func() bool {
		code, b := do("POST", "/Users/AuthenticateByName", "", map[string]string{"Username": "arrgo", "Pw": "arrgo-it-password"})
		json.Unmarshal(b, &auth)
		return code == 200 && auth.AccessToken != ""
	})
	_, b = do("GET", "/Library/VirtualFolders", auth.AccessToken, nil)
	defer jellyfinScanned.Do(func() {
		// Partial "media updated" notices only work on a library scanned at least once.
		do("POST", "/Library/Refresh", auth.AccessToken, nil)
		time.Sleep(20 * time.Second)
	})
	if !strings.Contains(string(b), "/data/media/movies") {
		os.MkdirAll("/data/media/movies", 0o755)
		code, b := do("POST", "/Library/VirtualFolders?name=Movies&collectionType=movies&paths=%2Fdata%2Fmedia%2Fmovies&refreshLibrary=false",
			auth.AccessToken, map[string]any{"LibraryOptions": map[string]any{}})
		if code >= 400 {
			t.Fatalf("jellyfin library: %d %s", code, b)
		}
	}
	return auth.AccessToken
}

// jellyfinHas reports whether Jellyfin knows a movie whose path contains needle.
func jellyfinHas(t *testing.T, base, token, needle string) bool {
	req, _ := http.NewRequest("GET", base+"/Items?Recursive=true&IncludeItemTypes=Movie&Fields=Path", nil)
	req.Header.Set("Authorization", `MediaBrowser Token="`+token+`"`)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	var out struct {
		Items []struct{ Name, Path string }
	}
	json.NewDecoder(resp.Body).Decode(&out)
	for _, it := range out.Items {
		if strings.Contains(it.Path, needle) {
			return true
		}
	}
	return false
}
