// Package pipeline ejecuta el post-proceso como lista de pasos y mueve la máquina de estados.
package pipeline

import (
	"context"
	"fmt"

	"github.com/jpandres/arrgo/internal/core"
)

// StepState asocia cada paso con el estado al que entra el job.
type StepState struct {
	State core.JobState
	Step  core.Step
}

// Pipeline es la lista configurable: verify → unpack → import (probe, extras, notify, cleanup dentro de import).
type Pipeline struct {
	Steps []StepState
	// Save persiste el job tras cada cambio de estado (app.db). Idempotencia: al reiniciar,
	// el job retoma desde el último estado guardado.
	Save func(ctx context.Context, j *core.Job) error
}

// Run procesa un job que acaba de terminar de descargarse.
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
