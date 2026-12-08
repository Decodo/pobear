package fault

import (
	"errors"
	"fmt"
)

type Kind string

const (
	Auth      Kind = "auth"
	Network   Kind = "network"
	Timeout   Kind = "timeout"
	HTTP      Kind = "http"
	Blocked   Kind = "blocked"
	RateLimit Kind = "rateLimit"
	Provider  Kind = "provider"
	Spec      Kind = "spec"
	Parse     Kind = "parse"
	Plugin    Kind = "plugin"

	ProviderCap Kind = "providerCap"
)

func IsFetchOutcome(k Kind) bool {
	switch k {
	case Auth, Network, Timeout, HTTP, Blocked, RateLimit, Provider:
		return true
	default:
		return false
	}
}

func Valid(k Kind) bool {
	switch k {
	case Auth, Network, Timeout, HTTP, Blocked, RateLimit, Provider, Spec, Parse, Plugin, ProviderCap:
		return true
	default:
		return false
	}
}

type ReasonError struct {
	Reason string
	Err    error
}

func (e *ReasonError) Error() string { return e.Err.Error() }

func (e *ReasonError) Unwrap() error { return e.Err }

func WithReason(reason string, err error) error {
	if reason == "" || err == nil {
		return err
	}
	return &ReasonError{Reason: reason, Err: err}
}

func FormatFailure(subject string, k Kind, err error) string {
	if k == "" {
		return fmt.Sprintf("%s: %v", subject, err)
	}
	label := string(k)
	if re, ok := errors.AsType[*ReasonError](err); ok && re.Reason != label {
		label += ": " + re.Reason
	}
	return fmt.Sprintf("%s [%s]: %v", subject, label, err)
}
