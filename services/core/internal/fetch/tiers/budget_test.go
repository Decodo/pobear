package tiers_test

import (
	"sync"
	"sync/atomic"
	"testing"

	"github.com/Decodo/pobear/services/core/internal/fetch/tiers"
)

func TestRequestBudgetZeroMeansNoCap(t *testing.T) {
	b := tiers.NewRequestBudget(0)
	for i := range 1000 {
		if !b.Take() {
			t.Fatalf("Take() #%d = false, want true -- a 0 cap means no cap", i+1)
		}
	}
}

func TestRequestBudgetStopsAtMax(t *testing.T) {
	b := tiers.NewRequestBudget(2)
	got := []bool{b.Take(), b.Take(), b.Take(), b.Take()}
	want := []bool{true, true, false, false}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("Take() results = %v, want %v", got, want)
		}
	}
}

func TestRequestBudgetConcurrentTakes(t *testing.T) {
	const max, callers = 10, 200
	b := tiers.NewRequestBudget(max)

	var granted atomic.Int64
	var wg sync.WaitGroup
	for range callers {
		wg.Go(func() {
			if b.Take() {
				granted.Add(1)
			}
		})
	}
	wg.Wait()

	if got := granted.Load(); got != max {
		t.Fatalf("granted = %d, want exactly %d out of %d concurrent callers", got, max, callers)
	}
}
