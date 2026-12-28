package metanode

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/macklus/arrgo/internal/catalog/providers/tmdb"
	"github.com/macklus/arrgo/internal/core"
)

// The catalog asks TMDB 10% below its limit.
func TestTMDBRateBelowTheLimit(t *testing.T) {
	if TMDBRate != 36 || TMDBWorkers >= 20 {
		t.Fatalf("rate %d, workers %d", TMDBRate, TMDBWorkers)
	}
}

// Titles are asked in parallel, never above the rate, and a 429 makes every request wait.
func TestTMDBFetchParallel(t *testing.T) {
	var mu sync.Mutex
	inFlight, maxInFlight := 0, 0
	limited := false
	var times []time.Time
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimPrefix(r.URL.Path, "/movie/")
		mu.Lock()
		times = append(times, time.Now())
		if id == "7" && !limited { // the first ask of title 7 hits the limit
			limited = true
			mu.Unlock()
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		inFlight++
		maxInFlight = max(maxInFlight, inFlight)
		mu.Unlock()
		time.Sleep(40 * time.Millisecond)
		mu.Lock()
		inFlight--
		mu.Unlock()
		if id == "13" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		fmt.Fprintf(w, `{"id":%s,"title":"Title %s","release_date":"2020-01-01"}`, id, id)
	}))
	defer srv.Close()

	var ids []string
	pops := map[string]float64{}
	for i := 1; i <= 60; i++ {
		ids = append(ids, fmt.Sprint(i))
		pops[fmt.Sprint(i)] = float64(i)
	}
	db := openMeta(t)
	src := &TMDBSource{TMDB: &tmdb.Client{BaseURL: srv.URL, Key: func() string { return "k" }}, Rate: 100, Workers: 8}
	start := time.Now()
	if err := src.fetch(context.Background(), db, time.Now(), core.KindMovie, ids, pops); err != nil {
		t.Fatal(err)
	}
	took := time.Since(start)
	if c := db.Count(context.Background()); c[core.KindMovie] != 59 {
		t.Fatalf("stored %v (59: title 13 is gone)", c)
	}
	if e, err := db.Get(context.Background(), core.KindMovie, "7"); err != nil || e.Title != "Title 7" {
		t.Fatalf("title 7 after the 429: %+v %v", e, err)
	}
	mu.Lock()
	defer mu.Unlock()
	if maxInFlight < 2 || maxInFlight > 8 {
		t.Fatalf("%d requests at a time", maxInFlight)
	}
	// 61 requests at 100 a second take 0.6 s at least, plus the 1 s pause; one at a time they
	// would take 60 × 40 ms = 2.4 s plus the pause.
	if took < 1500*time.Millisecond || took > 3*time.Second {
		t.Fatalf("took %s", took)
	}
	// Never above the rate: at most 51 requests in any half second (100 a second, burst 1).
	for i := range times {
		n := 0
		for _, tj := range times[i:] {
			if tj.Sub(times[i]) < 500*time.Millisecond {
				n++
			}
		}
		if n > 51 {
			t.Fatalf("%d requests in half a second", n)
		}
	}
	// A pause after the 429: a second with no request at all.
	for i := 1; i < len(times); i++ {
		if gap := times[i].Sub(times[i-1]); gap > 900*time.Millisecond {
			return // the pause is there
		}
	}
	t.Fatal("no pause after the 429")
}

// A title whose request times out or gets a server error is asked again; one that keeps
// failing is skipped and the run goes on. TMDB failing for every title, or a permanent error
// (a bad key), stops the run.
func TestTMDBFetchRetriesPassingFailures(t *testing.T) {
	defer func(r int, w time.Duration, n int) { tmdbRetries, tmdbRetryWait, tmdbMaxFailedInARow = r, w, n }(tmdbRetries, tmdbRetryWait, tmdbMaxFailedInARow)
	tmdbRetries, tmdbRetryWait, tmdbMaxFailedInARow = 3, time.Millisecond, 5

	var mu sync.Mutex
	asked := map[string]int{}
	down, badKey := false, false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimPrefix(r.URL.Path, "/movie/")
		mu.Lock()
		asked[id]++
		n := asked[id]
		mu.Unlock()
		switch {
		case badKey:
			w.WriteHeader(http.StatusUnauthorized)
			return
		case down, id == "4": // title 4 always fails
			w.WriteHeader(http.StatusBadGateway)
			return
		case id == "2" && n == 1: // title 2 times out once
			time.Sleep(300 * time.Millisecond)
		case id == "3" && n <= 2: // title 3 fails twice
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		fmt.Fprintf(w, `{"id":%s,"title":"Title %s","release_date":"2020-01-01"}`, id, id)
	}))
	defer srv.Close()
	client := &tmdb.Client{BaseURL: srv.URL, Key: func() string { return "k" }, HTTP: &http.Client{Timeout: 100 * time.Millisecond}}
	src := &TMDBSource{TMDB: client, Rate: 1000, Workers: 2, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	ids := []string{"1", "2", "3", "4", "5"}
	pops := map[string]float64{"1": 1, "2": 1, "3": 1, "4": 1, "5": 1}

	db := openMeta(t)
	if err := src.fetch(context.Background(), db, time.Now(), core.KindMovie, ids, pops); err != nil {
		t.Fatalf("one failing title stopped the run: %v", err)
	}
	if c := db.Count(context.Background()); c[core.KindMovie] != 4 {
		t.Fatalf("stored %v, want 4 (title 4 skipped)", c)
	}
	mu.Lock()
	if asked["2"] != 2 || asked["3"] != 3 || asked["4"] != 4 {
		t.Fatalf("asked %v (title 2 twice, 3 three times, 4 once and its 3 retries)", asked)
	}
	mu.Unlock()

	down = true
	var many []string
	for i := 10; i < 30; i++ {
		many = append(many, fmt.Sprint(i))
	}
	if err := src.fetch(context.Background(), openMeta(t), time.Now(), core.KindMovie, many, nil); err == nil || !strings.Contains(err.Error(), "in a row") {
		t.Fatalf("TMDB down: %v", err)
	}

	down, badKey = false, true
	if err := src.fetch(context.Background(), openMeta(t), time.Now(), core.KindMovie, []string{"40", "41"}, nil); err == nil || !strings.Contains(err.Error(), "HTTP 401") {
		t.Fatalf("bad key: %v", err)
	}
}
