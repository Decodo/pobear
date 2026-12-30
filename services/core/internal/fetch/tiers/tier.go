package tiers

import (
	"time"

	"github.com/Decodo/pobear/pkg/fault"
)

type Result struct {
	Status   int
	Body     []byte
	FinalURL string
	Tier     string
	Step     string
	Reason   string
	Attempts []Attempt
}

type Attempt struct {
	Tier     string
	Step     string
	Status   int
	Reason   string
	Kind     fault.Kind
	Duration time.Duration
}
