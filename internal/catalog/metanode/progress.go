package metanode

import (
	"context"
	"sync"
)

// Progress is how far a sync went: Done of Total in the current stage (bytes of a dump,
// platforms, ids...), Stage of Stages. Total 0 means the size is unknown (a provider's
// listing read page by page): only Done and the records written are known.
type Progress struct {
	Stage, Stages int
	Label         string // what the stage reads, e.g. "title.basics.tsv.gz"
	Done, Total   int64
	// Step is what the sync does once everything is read ("" = still reading): saving the
	// last titles, removing those the provider no longer has.
	Step string
}

// The finishing steps of a sync, as the pages show them.
const (
	StepSaving   = "Saving the last titles"
	StepSweeping = "Removing the titles the provider no longer has"
)

// Fraction is the share of the whole sync done, 0 to 1 (-1 when unknown).
func (p Progress) Fraction() float64 {
	if p.Total <= 0 {
		return -1
	}
	stages := max(p.Stages, 1)
	stage := min(max(p.Stage, 1), stages)
	f := min(float64(p.Done)/float64(p.Total), 1)
	return (float64(stage-1) + f) / float64(stages)
}

type progressKey struct{}

type progress struct {
	mu sync.Mutex
	p  Progress
	fn func(Progress)
}

// WithProgress makes the syncs run with ctx tell fn how far they are. fn is called often:
// it must be quick (it stores the value).
func WithProgress(ctx context.Context, fn func(Progress)) context.Context {
	return context.WithValue(ctx, progressKey{}, &progress{fn: fn})
}

func progressOf(ctx context.Context) *progress {
	p, _ := ctx.Value(progressKey{}).(*progress)
	return p
}

// stage starts stage i of n (1-based), reading what label names.
func stage(ctx context.Context, i, n int, label string) {
	if pr := progressOf(ctx); pr != nil {
		pr.mu.Lock()
		pr.p = Progress{Stage: i, Stages: n, Label: label}
		p := pr.p
		pr.mu.Unlock()
		pr.fn(p)
	}
}

// finishing reports the step a sync is in once everything is read (see Progress.Step).
func finishing(ctx context.Context, step string) {
	if pr := progressOf(ctx); pr != nil {
		pr.mu.Lock()
		pr.p.Step = step
		p := pr.p
		pr.mu.Unlock()
		pr.fn(p)
	}
}

// advance reports done of total in the current stage.
func advance(ctx context.Context, done, total int64) {
	if pr := progressOf(ctx); pr != nil {
		pr.mu.Lock()
		pr.p.Done, pr.p.Total = done, total
		p := pr.p
		pr.mu.Unlock()
		pr.fn(p)
	}
}
