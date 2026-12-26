package metanode

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Pages are asked a few at a time, never far ahead, handed over in order and the listing ends
// at the last one: what was asked after it is dropped, errors included.
func TestPagesParallel(t *testing.T) {
	var inFlight, maxInFlight, maxPage atomic.Int64
	fetch := func(_ context.Context, page int) ([]int, bool, error) {
		n := inFlight.Add(1)
		defer inFlight.Add(-1)
		for {
			m := maxInFlight.Load()
			if n <= m || maxInFlight.CompareAndSwap(m, n) {
				break
			}
		}
		for {
			m := maxPage.Load()
			if int64(page) <= m || maxPage.CompareAndSwap(m, int64(page)) {
				break
			}
		}
		time.Sleep(time.Duration(10+page%3*10) * time.Millisecond) // out of order answers
		if page == 3 {
			time.Sleep(600 * time.Millisecond) // one slow page (a rate limit): the rest must not run ahead
		}
		switch {
		case page > 20:
			return nil, false, errors.New("past the end")
		case page == 20:
			return []int{page}, true, nil
		}
		return []int{page}, false, nil
	}
	var got []int
	pages, err := pagesParallel(context.Background(), 1, fetch, func(e []int) error { got = append(got, e...); return nil })
	if err != nil || pages != 20 || len(got) != 20 {
		t.Fatalf("%d pages, %v, %v", pages, got, err)
	}
	for i, p := range got {
		if p != i+1 {
			t.Fatalf("out of order: %v", got)
		}
	}
	if m := maxInFlight.Load(); m < 2 || m > int64(pageWorkers) {
		t.Fatalf("%d pages at a time", m)
	}
	if m := maxPage.Load(); m > int64(20+2*pageWorkers) {
		t.Fatalf("asked up to page %d", m)
	}
	// An error before the last page stops the listing.
	_, err = pagesParallel(context.Background(), 1, func(ctx context.Context, page int) ([]int, bool, error) {
		if page == 5 {
			return nil, false, errors.New("page 5 failed")
		}
		return []int{page}, page == 9, nil
	}, func([]int) error { return nil })
	if err == nil || err.Error() != "page 5 failed" {
		t.Fatalf("error before the end: %v", err)
	}
}

func TestEachParallel(t *testing.T) {
	var inFlight, maxInFlight atomic.Int64
	var mu sync.Mutex
	sum := 0
	items := []int{1, 2, 3, 4, 5, 6, 7, 8}
	err := eachParallel(context.Background(), 3, items, func(_ context.Context, n int) int {
		c := inFlight.Add(1)
		defer inFlight.Add(-1)
		for {
			m := maxInFlight.Load()
			if c <= m || maxInFlight.CompareAndSwap(m, c) {
				break
			}
		}
		time.Sleep(20 * time.Millisecond)
		return n * 2
	}, func(_ int, r int) error { mu.Lock(); sum += r; mu.Unlock(); return nil })
	if err != nil || sum != 72 || maxInFlight.Load() != 3 {
		t.Fatalf("sum %d, %d at a time, %v", sum, maxInFlight.Load(), err)
	}
	stop := errors.New("stop")
	if err := eachParallel(context.Background(), 2, items, func(context.Context, int) int { return 0 },
		func(int, int) error { return stop }); !errors.Is(err, stop) {
		t.Fatalf("handle error: %v", err)
	}
}
