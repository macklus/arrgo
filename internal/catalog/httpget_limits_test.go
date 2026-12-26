package catalog

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

func TestBelow(t *testing.T) {
	if d := Below(1); d < 1110*time.Millisecond || d > 1112*time.Millisecond {
		t.Fatalf("Below(1) = %s", d)
	}
	if d := Below(2); d < 555*time.Millisecond || d > 556*time.Millisecond {
		t.Fatalf("Below(2) = %s", d)
	}
}

// A "too many requests" pauses every call of the getter, not only the one that got it.
func TestGetterSharedPause(t *testing.T) {
	var mu sync.Mutex
	var times []time.Time
	first := true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		times = append(times, time.Now())
		if first {
			first = false
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	g := &JSONGetter{Name: "test"}
	var out map[string]any
	if err := g.Get(context.Background(), srv.URL+"/a", 0, &out); err == nil {
		t.Fatal("the first call is rate limited")
	}
	start := time.Now()
	if err := g.Get(context.Background(), srv.URL+"/b", 0, &out); err != nil {
		t.Fatal(err)
	}
	if waited := time.Since(start); waited < 900*time.Millisecond {
		t.Fatalf("another call went on after %s", waited)
	}
}

// The spacing follows the limit a minute the provider announces, 10% below it.
func TestGetterFollowsAnnouncedLimit(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-RateLimit-Limit", "90")
		w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	g := &JSONGetter{Name: "test", Interval: 10 * time.Millisecond, PerMinute: "X-RateLimit-Limit"}
	var out map[string]any
	if err := g.Get(context.Background(), srv.URL, 0, &out); err != nil {
		t.Fatal(err)
	}
	if d := g.CurrentInterval(); d != Below(1.5) { // 90 a minute = 1.5 a second
		t.Fatalf("interval %s, want %s", d, Below(1.5))
	}
}
