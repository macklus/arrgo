package load

import (
	"context"
	"sync/atomic"
	"testing"
	"time"
)

func TestParsePressure(t *testing.T) {
	v, ok := parsePressure("some avg10=12.34 avg60=5.00 avg300=1.00 total=123\nfull avg10=3.00 avg60=0.00 avg300=0.00 total=1\n")
	if !ok || v != 12.34 {
		t.Fatalf("got %v %v", v, ok)
	}
	if _, ok := parsePressure("garbage"); ok {
		t.Fatal("garbage parsed")
	}
}

func TestBusy(t *testing.T) {
	g := &Guard{Limits: Limits{Enabled: true, CPU: 60, IO: 50, Memory: 20, MinFreeMB: 256}}
	for _, c := range []struct {
		name   string
		r      Reading
		paused bool
		busy   bool
	}{
		{"quiet", Reading{PSI: true, CPU: 10, IO: 5, FreeMB: 4000}, false, false},
		{"cpu", Reading{PSI: true, CPU: 70, FreeMB: 4000}, false, true},
		{"disk", Reading{PSI: true, IO: 55, FreeMB: 4000}, false, true},
		{"memory pressure", Reading{PSI: true, Memory: 25, FreeMB: 4000}, false, true},
		{"memory free", Reading{PSI: true, FreeMB: 100}, false, true},
		{"memory unknown", Reading{PSI: true, FreeMB: -1}, false, false},
		// Paused work goes on only well under the limit.
		{"paused, just under", Reading{PSI: true, IO: 45, FreeMB: 4000}, true, true},
		{"paused, well under", Reading{PSI: true, IO: 30, FreeMB: 4000}, true, false},
		// Without /proc/pressure: the load average against the CPUs.
		{"load ok", Reading{Load1: 3, CPUs: 4, FreeMB: -1}, false, false},
		{"load high", Reading{Load1: 10, CPUs: 4, FreeMB: -1}, false, true},
	} {
		if got := g.busy(c.r, c.paused) != ""; got != c.busy {
			t.Errorf("%s: busy %v, want %v", c.name, got, c.busy)
		}
	}
}

// Wait blocks while the machine is busy and returns once it is not; a nil or disabled Guard
// never blocks; an ended context stops the wait.
func TestWait(t *testing.T) {
	ctx := context.Background()
	if err := (*Guard)(nil).Wait(ctx); err != nil {
		t.Fatal(err)
	}
	if err := WaitCtx(ctx); err != nil {
		t.Fatal(err)
	}
	var cpu atomic.Int64
	cpu.Store(90)
	g := &Guard{Limits: Limits{Enabled: true, CPU: 60}, Every: time.Millisecond,
		Read: func() Reading { return Reading{PSI: true, CPU: float64(cpu.Load()), FreeMB: -1} }}

	done := make(chan error, 1)
	go func() { done <- WaitCtx(With(ctx, g)) }()
	select {
	case <-done:
		t.Fatal("Wait returned while the machine is busy")
	case <-time.After(50 * time.Millisecond):
	}
	if why, _ := g.Paused(); why == "" {
		t.Fatal("not reported as paused")
	}
	cpu.Store(10)
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Wait did not return once the machine was quiet")
	}
	if why, _ := g.Paused(); why != "" {
		t.Fatalf("still paused: %s", why)
	}

	cpu.Store(90)
	g.at = time.Time{}
	cctx, cancel := context.WithCancel(ctx)
	go func() { time.Sleep(20 * time.Millisecond); cancel() }()
	if err := g.Wait(cctx); err == nil {
		t.Fatal("a cancelled wait returned no error")
	}

	g.Limits.Enabled = false
	if err := g.Wait(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestWorkers(t *testing.T) {
	if Workers(3) != 3 || Workers(0) < 1 {
		t.Fatal(Workers(0))
	}
}
