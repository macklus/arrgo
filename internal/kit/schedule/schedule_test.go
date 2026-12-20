package schedule

import (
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
