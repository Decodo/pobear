package tiers

import (
	"errors"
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

type notSentError struct{ error }

func (e notSentError) Unwrap() error { return e.error }

func notSent(err error) error { return notSentError{err} }

func NothingSent(err error) bool {
	var e notSentError
	return errors.As(err, &e)
}
