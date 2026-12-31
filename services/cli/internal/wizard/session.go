package wizard

import (
	"context"
	"strings"
	"sync"

	"github.com/Decodo/pobear/pkg/exitcode"
	"github.com/Decodo/pobear/services/cli/internal/telemetry"
	"github.com/Decodo/pobear/services/core"
)

type session struct {
	ctx      context.Context
	paths    core.Paths
	browsers []string
	jobs     *jobTracker

	telemetry *telemetry.Recorder
}

func (s session) countedRun(job func(ctx context.Context) (status string, rows []resultRow)) runFinishedMsg {
	ctx, run := s.telemetry.Begin(s.ctx)
	status, rows := job(ctx)
	code := exitcode.Success
	if strings.HasPrefix(status, "✗") {
		code = exitcode.Fatal
	}
	run.End(code)
	return runFinishedMsg{status: status, rows: rows}
}

type jobTracker struct {
	mu      sync.Mutex
	stopped bool
	running int
	wg      sync.WaitGroup
}

func (t *jobTracker) begin() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.stopped {
		return false
	}
	t.running++
	t.wg.Add(1)
	return true
}

func (t *jobTracker) done() {
	t.mu.Lock()
	t.running--
	t.mu.Unlock()
	t.wg.Done()
}

func (t *jobTracker) stop() (running int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.stopped = true
	return t.running
}

func (t *jobTracker) wait() {
	t.wg.Wait()
}
