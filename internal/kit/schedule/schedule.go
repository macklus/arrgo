// Package schedule runs periodic work aligned to the wall clock, so that every job with the
// same (or a multiple) interval wakes up at the same instant. On a NAS this means the disks
// are woken once per cycle instead of at scattered moments, and stay asleep in between.
package schedule

import (
	"context"
	"log/slog"
	"runtime/debug"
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
			call(ctx, slog.Default(), "periodic job", fn)
		}
	}
}

// Go runs fn in its own goroutine. A panic is logged with its stack and fn starts again a
// minute later, until ctx ends: one bad payload never stops the whole process.
func Go(ctx context.Context, log *slog.Logger, name string, fn func(context.Context)) {
	go func() {
		for call(ctx, log, name, fn) {
			t := time.NewTimer(restartAfter)
			select {
			case <-ctx.Done():
				t.Stop()
				return
			case <-t.C:
			}
		}
	}()
}

// restartAfter is the pause before Go starts a task again after a panic.
var restartAfter = time.Minute

// call runs fn and reports whether it panicked.
func call(ctx context.Context, log *slog.Logger, name string, fn func(context.Context)) (panicked bool) {
	defer func() {
		if r := recover(); r != nil {
			log.Error("background task panicked", "task", name, "panic", r, "stack", string(debug.Stack()))
			panicked = true
		}
	}()
	fn(ctx)
	return false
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
