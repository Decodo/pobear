package tiers

import "sync/atomic"

type RequestBudget struct {
	max  int64
	used atomic.Int64
}

func NewRequestBudget(max int) *RequestBudget {
	if max <= 0 {
		return nil
	}
	return &RequestBudget{max: int64(max)}
}

func (b *RequestBudget) Take() bool {
	if b == nil {
		return true
	}
	return b.used.Add(1) <= b.max
}

func (b *RequestBudget) Max() int {
	if b == nil {
		return 0
	}
	return int(b.max)
}
