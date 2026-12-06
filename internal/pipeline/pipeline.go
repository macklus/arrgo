// Package pipeline runs post-processing as a list of steps and drives the state machine.
package pipeline

import (
	"context"
	"fmt"

	"github.com/macklus/arrgo/internal/core"
)

// StepState binds each step to the state the job enters.
type StepState struct {
	State core.JobState
	Step  core.Step
}

// Pipeline is the configurable list: verify → unpack → import (probe, extras, notify and cleanup run inside import).
type Pipeline struct {
	Steps []StepState
	// Save persists the job after every state change (app.db). Idempotency: after a restart
	// the job resumes from the last saved state.
	Save func(ctx context.Context, j *core.Job) error
}

// Run processes a job whose download has just finished.
func (p *Pipeline) Run(ctx context.Context, j *core.Job) error {
	for _, s := range p.Steps {
		if err := j.Move(s.State); err != nil {
			return err
		}
		if err := p.save(ctx, j); err != nil {
			return err
		}
		if err := s.Step.Run(ctx, j); err != nil {
			j.Error = fmt.Sprintf("%s: %v", s.Step.Name(), err)
			_ = j.Move(core.StateFailed)
			_ = p.save(ctx, j)
			return err
		}
	}
	if err := j.Move(core.StateImported); err != nil {
		return err
	}
	return p.save(ctx, j)
}

func (p *Pipeline) save(ctx context.Context, j *core.Job) error {
	if p.Save == nil {
		return nil
	}
	return p.Save(ctx, j)
}
