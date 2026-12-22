package core

import (
	"testing"
	"time"
)

func TestRetryAfterIsClamped(t *testing.T) {
	for h, want := range map[string]time.Duration{
		"":            time.Minute,
		"5":           time.Minute,
		"120":         2 * time.Minute,
		"10000000000": 24 * time.Hour,
		"-3":          time.Minute,
		"soon":        time.Minute,
	} {
		if got := RetryAfter(h, time.Minute); got != want {
			t.Errorf("RetryAfter(%q) = %s, want %s", h, got, want)
		}
	}
}
