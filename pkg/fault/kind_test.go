package fault_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/Decodo/pobear/pkg/fault"
)

func TestKind(t *testing.T) {
	cases := []struct {
		kind             string
		wantValid        bool
		wantFetchOutcome bool
	}{
		{"auth", true, true},
		{"network", true, true},
		{"timeout", true, true},
		{"http", true, true},
		{"blocked", true, true},
		{"rateLimit", true, true},
		{"provider", true, true},
		{"spec", true, false},
		{"parse", true, false},
		{"plugin", true, false},
		{"bogus", false, false},
		{"", false, false},
		{"Auth", false, false},
		{"ratelimit", false, false},
		{" auth", false, false},
		{"authentication", false, false},
	}

	for _, c := range cases {
		t.Run(c.kind, func(t *testing.T) {
			if c.wantFetchOutcome && !c.wantValid {
				t.Fatalf("test case %q: wantFetchOutcome true requires wantValid true — a fetch-outcome kind is always valid", c.kind)
			}

			k := fault.Kind(c.kind)
			if got := fault.Valid(k); got != c.wantValid {
				t.Errorf("Valid(%q) = %v, want %v", c.kind, got, c.wantValid)
			}
			if got := fault.IsFetchOutcome(k); got != c.wantFetchOutcome {
				t.Errorf("IsFetchOutcome(%q) = %v, want %v", c.kind, got, c.wantFetchOutcome)
			}
		})
	}
}

func TestFormatFailure(t *testing.T) {
	err := errors.New("connection refused")

	if got, want := fault.FormatFailure("https://a.test", fault.Network, err), "https://a.test [network]: connection refused"; got != want {
		t.Errorf("FormatFailure with a kind = %q, want %q", got, want)
	}
	if got, want := fault.FormatFailure("https://a.test", "", err), "https://a.test: connection refused"; got != want {
		t.Errorf("FormatFailure with no kind = %q, want %q", got, want)
	}
}

func TestFormatFailureWithReason(t *testing.T) {
	base := errors.New("tiers: http status 403")
	cases := []struct {
		name string
		kind fault.Kind
		err  error
		want string
	}{
		{name: "reason differs from kind", kind: fault.Blocked, err: fault.WithReason("status-403", base), want: "https://a.test [blocked: status-403]: tiers: http status 403"},
		{name: "reason equals kind", kind: fault.Timeout, err: fault.WithReason("timeout", base), want: "https://a.test [timeout]: tiers: http status 403"},
		{name: "reason found through wrapping", kind: fault.Blocked, err: fmt.Errorf("scrape: %w", fault.WithReason("empty-page", base)), want: "https://a.test [blocked: empty-page]: scrape: tiers: http status 403"},
		{name: "steps", kind: fault.Blocked, err: fault.WithSteps([]string{"local", "local+chrome"}, fault.WithReason("status-403", base)), want: "https://a.test [blocked: status-403] after local, local+chrome: tiers: http status 403"},
		{name: "no steps", kind: fault.Blocked, err: fault.WithSteps(nil, base), want: "https://a.test [blocked]: tiers: http status 403"},
		{name: "no reason", kind: fault.Blocked, err: base, want: "https://a.test [blocked]: tiers: http status 403"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := fault.FormatFailure("https://a.test", c.kind, c.err); got != c.want {
				t.Errorf("FormatFailure = %q, want %q", got, c.want)
			}
		})
	}
}

func TestWithReason(t *testing.T) {
	base := errors.New("boom")
	err := fault.WithReason("status-403", base)
	if !errors.Is(err, base) {
		t.Error("errors.Is(WithReason(..., base), base) = false, want true")
	}
	if err.Error() != "boom" {
		t.Errorf("Error() = %q, want the wrapped message unchanged", err.Error())
	}
	if got := fault.WithReason("", base); got != base {
		t.Errorf("WithReason with no reason = %v, want the original error", got)
	}
	if got := fault.WithReason("status-403", nil); got != nil {
		t.Errorf("WithReason with a nil error = %v, want nil", got)
	}
}
