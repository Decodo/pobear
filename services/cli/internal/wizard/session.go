package wizard

import (
	"context"
	"sync"

	"github.com/Decodo/pobear/services/core"
)

type session struct {
	ctx      context.Context
	paths    core.Paths
	browsers []string
	jobs     *jobTracker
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
