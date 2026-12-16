package app

import "sync"

// startupPhase is when a contribution runs. VS Code calls its earliest phase
// BlockStartup and its first frame AfterRestored; these are the two the app
// needs. Contributions choose a phase when they are registered, and the phase
// is run once by the startup path that reaches it.
type startupPhase string

const (
	startupBlockStartup    startupPhase = "blockStartup"
	startupAfterFirstFrame startupPhase = "afterFirstFrame"
)

type startupStep struct {
	id   string // module.action, unique across both phases
	mark string
	run  func()
}

// startupRunner owns the contributions registered for each phase. Registration
// closes when a phase starts. Keep IDs after releasing the callbacks so a
// later phase cannot accidentally install the same contribution again.
type startupRunner struct {
	mu    sync.Mutex
	ids   map[string]startupPhase
	steps map[startupPhase][]startupStep
	ran   map[startupPhase]bool
}

func newStartupRunner() *startupRunner {
	return &startupRunner{
		ids:   make(map[string]startupPhase),
		steps: make(map[startupPhase][]startupStep),
		ran:   make(map[startupPhase]bool),
	}
}

func (p *startupRunner) register(phase startupPhase, step startupStep) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if phase != startupBlockStartup && phase != startupAfterFirstFrame || step.id == "" || step.run == nil {
		panic("invalid startup contribution: " + step.id + " in " + string(phase))
	}
	if p.ran[phase] {
		panic("late startup contribution: " + step.id + " in " + string(phase))
	}
	if prev, ok := p.ids[step.id]; ok {
		panic("duplicate startup contribution: " + step.id + " already in " + string(prev))
	}
	p.ids[step.id] = phase
	p.steps[phase] = append(p.steps[phase], step)
}

func (p *startupRunner) run(phase startupPhase) {
	p.mu.Lock()
	if p.ran[phase] {
		p.mu.Unlock()
		return
	}
	p.ran[phase] = true
	steps := p.steps[phase]
	delete(p.steps, phase)
	p.mu.Unlock()
	for _, step := range steps {
		step.run()
		if step.mark != "" {
			markStartup(step.mark)
		}
	}
}
