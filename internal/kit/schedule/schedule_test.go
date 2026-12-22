package schedule

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"
)

func TestNextAligns(t *testing.T) {
	now := time.Date(2026, 12, 20, 9, 17, 3, 0, time.UTC)
	if got, want := Next(now, 2*time.Hour), time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC); !got.Equal(want) {
		t.Fatalf("Next 2h = %v, want %v", got, want)
	}
	if got, want := Next(now, 6*time.Hour), time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC); !got.Equal(want) {
		t.Fatalf("Next 6h = %v, want %v", got, want)
	}
	// On an exact slot, the next one is a full interval later.
	slot := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	if got := Next(slot, 2*time.Hour); !got.Equal(slot.Add(2 * time.Hour)) {
		t.Fatalf("Next on slot = %v", got)
	}
	if got := Next(now, 0); !got.Equal(time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)) {
		t.Fatalf("Next default = %v", got)
	}
}

func TestGoRestartsAfterAPanic(t *testing.T) {
	restartAfter = time.Millisecond
	defer func() { restartAfter = time.Minute }()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	runs := make(chan int, 3)
	n := 0
	Go(ctx, slog.New(slog.NewTextHandler(io.Discard, nil)), "test", func(context.Context) {
		n++
		runs <- n
		if n == 1 {
			panic("bad payload")
		}
	})
	for want := 1; want <= 2; want++ {
		select {
		case got := <-runs:
			if got != want {
				t.Fatalf("run %d, want %d", got, want)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("run %d did not happen", want)
		}
	}
}
