package pipeline

import (
	"context"
	"errors"
	"testing"

	"github.com/macklus/arrgo/internal/core"
)

type step struct {
	name string
	err  error
}

func (s step) Name() string                         { return s.name }
func (s step) Run(context.Context, *core.Job) error { return s.err }

func steps(unpackErr error) []StepState {
	return []StepState{
		{core.StateVerifying, step{"verify", nil}},
		{core.StateUnpacking, step{"unpack", unpackErr}},
		{core.StateImporting, step{"import", nil}},
	}
}

func TestRunOK(t *testing.T) {
	var seen []core.JobState
	p := &Pipeline{Steps: steps(nil), Save: func(_ context.Context, j *core.Job) error { seen = append(seen, j.State); return nil }}
	j := &core.Job{State: core.StateDownloaded}
	if err := p.Run(context.Background(), j); err != nil {
		t.Fatal(err)
	}
	if j.State != core.StateImported || len(seen) != 4 {
		t.Fatalf("state %s, saved %v", j.State, seen)
	}
}

func TestRunFail(t *testing.T) {
	p := &Pipeline{Steps: steps(errors.New("unknown password"))}
	j := &core.Job{State: core.StateDownloaded}
	if err := p.Run(context.Background(), j); err == nil {
		t.Fatal("should fail")
	}
	if j.State != core.StateFailed || j.Error == "" {
		t.Fatalf("state %s, error %q", j.State, j.Error)
	}
}
