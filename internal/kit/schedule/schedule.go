// Package schedule runs periodic work aligned to the wall clock, so that every job with the
// same (or a multiple) interval wakes up at the same instant. On a NAS this means the disks
// are woken once per cycle instead of at scattered moments, and stay asleep in between.
package schedule

import (
	"context"
	"time"
)

// Cycle is the default period of background work: sources are read again every two hours,
// and the other periodic jobs use multiples of it.
const Cycle = 2 * time.Hour

// Next returns the first instant after now that is a whole multiple of every since the Unix
// epoch (in UTC). Jobs whose intervals divide each other therefore coincide.
func Next(now time.Time, every time.Duration) time.Time {
	if every <= 0 {
		every = Cycle
	}
	return now.Truncate(every).Add(every)
}

// Every calls fn at every aligned slot of the interval until ctx ends. It does not call fn at
// start: callers that need a first run at start-up do it themselves. every <= 0 disables it.
func Every(ctx context.Context, every time.Duration, fn func(context.Context)) {
	if every <= 0 {
		return
	}
	for {
		t := time.NewTimer(time.Until(Next(time.Now(), every)))
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
			fn(ctx)
		}
	}
}

// Wait blocks until the next aligned slot of every, a wake signal or the end of ctx. It
// reports false when ctx ended.
func Wait(ctx context.Context, every time.Duration, wake <-chan struct{}) bool {
	t := time.NewTimer(time.Until(Next(time.Now(), every)))
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-wake:
	case <-t.C:
	}
	return true
}
