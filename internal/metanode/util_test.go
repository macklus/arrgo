package metanode

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func fastRetries(t *testing.T) {
	old := retryWait
	retryWait = time.Millisecond
	t.Cleanup(func() { retryWait = old })
}

// A dump whose connection breaks halfway is resumed with a Range request and read whole.
func TestOpenResumes(t *testing.T) {
	fastRetries(t)
	data := bytes.Repeat([]byte("0123456789abcdef"), 64<<10) // 1 MiB
	var cuts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := 0
		if rg := r.Header.Get("Range"); rg != "" {
			if r.Header.Get("If-Range") != `"v1"` {
				t.Errorf("resume without If-Range: %q", r.Header.Get("If-Range"))
			}
			start, _ = strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(rg, "bytes="), "-"))
		}
		w.Header().Set("ETag", `"v1"`)
		w.Header().Set("Accept-Ranges", "bytes")
		w.Header().Set("Content-Length", strconv.Itoa(len(data)-start))
		if start > 0 {
			w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, len(data)-1, len(data)))
			w.WriteHeader(http.StatusPartialContent)
		}
		rest := data[start:]
		if cuts.Load() < 3 && len(rest) > 100<<10 { // send a part, then break the connection
			cuts.Add(1)
			w.Write(rest[:100<<10])
			w.(http.Flusher).Flush()
			conn, _, _ := w.(http.Hijacker).Hijack()
			conn.Close()
			return
		}
		w.Write(rest)
	}))
	defer srv.Close()
	resp, err := open(context.Background(), nil, srv.URL+"/dump.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	got, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, data) || cuts.Load() != 3 {
		t.Fatalf("read %d of %d bytes after %d cuts", len(got), len(data), cuts.Load())
	}
}

// Server errors and resets are retried; a missing file is not.
func TestDoRetries(t *testing.T) {
	fastRetries(t)
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		switch {
		case r.URL.Path == "/missing":
			http.NotFound(w, r)
		case n == 1 && r.Method == http.MethodHead:
			conn, _, _ := w.(http.Hijacker).Hijack() // connection reset
			conn.Close()
		case n <= 3:
			w.WriteHeader(http.StatusServiceUnavailable)
		default:
			w.Write([]byte("ok"))
		}
	}))
	defer srv.Close()
	if _, err := head(context.Background(), nil, srv.URL+"/latest"); err != nil {
		t.Fatalf("head after a reset and 503s: %v", err)
	}
	calls.Store(10)
	before := calls.Load()
	if _, err := open(context.Background(), nil, srv.URL+"/missing"); err == nil || calls.Load() != before+1 {
		t.Fatalf("404 retried or accepted: %v (%d calls)", err, calls.Load()-before)
	}
}
