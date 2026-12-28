// Package load keeps arrgo's background work (catalog indexing, library scans, file probes)
// from saturating the machine: Guard.Wait pauses the work while the machine is busy, and
// Lower runs a helper program at low CPU and disk priority.
//
// "Busy" is read from Linux pressure stall information (/proc/pressure: the share of time
// tasks waited for CPU, disk or memory in the last 10 seconds) and from the memory left
// (/proc/meminfo). Without /proc/pressure the load average stands in for CPU and disk. The
// readings are of the whole machine, also inside a container, which is what is protected.
package load

import (
	"bufio"
	"context"
	"fmt"
	"log/slog"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Limits are the thresholds of a Guard.
type Limits struct {
	Enabled bool
	// CPU, IO and Memory are the pressure (percent of the last 10 s in which some task
	// waited for that resource) above which the background work pauses.
	CPU, IO, Memory float64
	// MinFreeMB pauses the work while the memory available is below it.
	MinFreeMB int
}

// Reading is the state of the machine.
type Reading struct {
	PSI             bool    // CPU, IO and Memory come from /proc/pressure
	CPU, IO, Memory float64 // pressure, percent
	Load1           float64 // load average of the last minute
	CPUs            int
	FreeMB          int // memory available; -1 = unknown
}

// resume is the share of a threshold the reading must fall under for paused work to go on:
// without it the work would start and stop at every reading around the threshold.
const resume = 0.7

// Guard pauses background work while the machine is busy. The zero value and a nil Guard
// never pause.
type Guard struct {
	Limits Limits
	Log    *slog.Logger
	// Every is how often a paused Wait reads the machine again (default 2 s).
	Every time.Duration
	// Read reads the machine; tests replace it.
	Read func() Reading

	mu     sync.Mutex
	at     time.Time // of the last reading
	last   Reading
	reason string    // why the work is paused ("" = it is not)
	since  time.Time // when it paused
}

// New returns a Guard with the limits given.
func New(l Limits, log *slog.Logger) *Guard { return &Guard{Limits: l, Log: log} }

// Wait returns at once when the machine is not busy; otherwise it blocks until the machine
// is under the limits again, or ctx ends (its error is returned then).
func (g *Guard) Wait(ctx context.Context) error {
	if g == nil || !g.Limits.Enabled {
		return ctx.Err()
	}
	for {
		if g.check() == "" {
			return ctx.Err()
		}
		every := g.Every
		if every <= 0 {
			every = 2 * time.Second
		}
		t := time.NewTimer(every)
		select {
		case <-ctx.Done():
			t.Stop()
			return ctx.Err()
		case <-t.C:
		}
	}
}

// Work that throttles (Throttle) slows down from slowFrom of a limit, waiting up to
// maxSlow between its steps at the limit: the pressure is an average of the last 10
// seconds, so work that only stopped at the limit would push the machine past it first.
const (
	slowFrom = 0.5
	maxSlow  = 500 * time.Millisecond
)

// Throttle is Wait for work done in many small steps (a file of a library scan): it pauses
// over the limits, as Wait, and below them waits a little between steps once the machine
// passes half a limit, more the closer it gets.
func (g *Guard) Throttle(ctx context.Context) error {
	if err := g.Wait(ctx); err != nil || g == nil || !g.Limits.Enabled {
		return err
	}
	g.mu.Lock()
	share := g.share(g.last)
	g.mu.Unlock()
	if share <= slowFrom {
		return nil
	}
	d := time.Duration(float64(maxSlow) * min((share-slowFrom)/(1-slowFrom), 1))
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// share is how close a reading is to the limits: the highest of its values over its limit
// (1 = at a limit).
func (g *Guard) share(r Reading) float64 {
	l := g.Limits
	best := 0.0
	of := func(v, limit float64) {
		if limit > 0 {
			best = max(best, v/limit)
		}
	}
	if r.PSI {
		of(r.CPU, l.CPU)
		of(r.IO, l.IO)
		of(r.Memory, l.Memory)
	} else if r.CPUs > 0 && l.CPU > 0 {
		of(r.Load1, float64(r.CPUs)*l.CPU/25)
	}
	if r.FreeMB > 0 && l.MinFreeMB > 0 {
		of(float64(l.MinFreeMB), float64(r.FreeMB))
	}
	return best
}

// Paused tells whether the background work is paused, why and since when.
func (g *Guard) Paused() (reason string, since time.Time) {
	if g == nil {
		return "", time.Time{}
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if time.Since(g.at) > 10*time.Second {
		return "", time.Time{} // nothing waited lately: no work is paused
	}
	return g.reason, g.since
}

// check reads the machine (at most once a second) and updates the paused state.
func (g *Guard) check() string {
	g.mu.Lock()
	defer g.mu.Unlock()
	if now := time.Now(); g.at.IsZero() || now.Sub(g.at) >= time.Second {
		read := g.Read
		if read == nil {
			read = ReadMachine
		}
		g.last, g.at = read(), now
		reason := g.busy(g.last, g.reason != "")
		switch {
		case reason != "" && g.reason == "":
			g.since = now
			g.log("background work paused: the machine is busy", "why", reason)
		case reason == "" && g.reason != "":
			g.log("background work resumed", "paused", now.Sub(g.since).Round(time.Second).String())
		}
		g.reason = reason
	}
	return g.reason
}

func (g *Guard) log(msg string, args ...any) {
	if g.Log != nil {
		g.Log.Info(msg, args...)
	}
}

// busy returns why r is over the limits ("" when it is not). Work already paused goes on
// only under resume times the limits.
func (g *Guard) busy(r Reading, paused bool) string {
	l, f := g.Limits, 1.0
	if paused {
		f = resume
	}
	over := func(v, limit float64) bool { return limit > 0 && v > limit*f }
	if r.FreeMB >= 0 && l.MinFreeMB > 0 && float64(r.FreeMB) < float64(l.MinFreeMB)/f {
		return fmt.Sprintf("only %d MB of memory free", r.FreeMB)
	}
	if r.PSI {
		switch {
		case over(r.Memory, l.Memory):
			return fmt.Sprintf("memory pressure %.0f%%", r.Memory)
		case over(r.IO, l.IO):
			return fmt.Sprintf("disk pressure %.0f%%", r.IO)
		case over(r.CPU, l.CPU):
			return fmt.Sprintf("CPU pressure %.0f%%", r.CPU)
		}
		return ""
	}
	// Load average: tasks running or waiting for CPU or disk. Twice the CPUs at the CPU limit
	// of 50% (one task waiting for each running one).
	if r.CPUs > 0 && l.CPU > 0 && r.Load1 > float64(r.CPUs)*l.CPU/25*f {
		return fmt.Sprintf("load %.1f on %d CPUs", r.Load1, r.CPUs)
	}
	return ""
}

// ReadMachine reads /proc.
func ReadMachine() Reading {
	r := Reading{CPUs: runtime.NumCPU(), FreeMB: -1}
	cpu, okC := pressure("/proc/pressure/cpu")
	io, okI := pressure("/proc/pressure/io")
	mem, okM := pressure("/proc/pressure/memory")
	if okC && okI && okM {
		r.PSI, r.CPU, r.IO, r.Memory = true, cpu, io, mem
	}
	if b, err := os.ReadFile("/proc/loadavg"); err == nil {
		if f := strings.Fields(string(b)); len(f) > 0 {
			r.Load1, _ = strconv.ParseFloat(f[0], 64)
		}
	}
	if f, err := os.Open("/proc/meminfo"); err == nil {
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			if v, ok := strings.CutPrefix(sc.Text(), "MemAvailable:"); ok {
				if kb, err := strconv.Atoi(strings.TrimSuffix(strings.TrimSpace(v), " kB")); err == nil {
					r.FreeMB = kb / 1024
				}
				break
			}
		}
		f.Close()
	}
	return r
}

// pressure reads the "some avg10" of a pressure file.
func pressure(path string) (float64, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, false
	}
	return parsePressure(string(b))
}

func parsePressure(s string) (float64, bool) {
	for _, line := range strings.Split(s, "\n") {
		if !strings.HasPrefix(line, "some ") {
			continue
		}
		for _, f := range strings.Fields(line) {
			if v, ok := strings.CutPrefix(f, "avg10="); ok {
				n, err := strconv.ParseFloat(v, 64)
				return n, err == nil
			}
		}
	}
	return 0, false
}

type ctxKey struct{}

// With returns ctx carrying g, for work that only receives a context (catalog syncs).
func With(ctx context.Context, g *Guard) context.Context { return context.WithValue(ctx, ctxKey{}, g) }

// WaitCtx waits on the Guard of ctx, if any.
func WaitCtx(ctx context.Context) error {
	g, _ := ctx.Value(ctxKey{}).(*Guard)
	return g.Wait(ctx)
}

// Workers is how many CPUs the parallel background work uses: every CPU but one, so the
// machine keeps one for everything else (at least 1).
func Workers(configured int) int {
	if configured > 0 {
		return configured
	}
	return max(1, runtime.NumCPU()-1)
}
