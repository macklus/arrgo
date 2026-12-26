package metanode

import (
	"context"
	"fmt"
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
