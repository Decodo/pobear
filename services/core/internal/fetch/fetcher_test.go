package fetch_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Decodo/pobear/pkg/fault"
	"github.com/Decodo/pobear/pkg/jobspec"
	"github.com/Decodo/pobear/services/core/internal/fetch"
	"github.com/Decodo/pobear/services/core/internal/fetch/tiers"
)

type fakeTier struct {
	results []fakeTierResult
	calls   int
}

type fakeTierResult struct {
	result *tiers.Result
	fault  fault.Kind
	err    error
}

func (f *fakeTier) Fetch(_ context.Context, _ jobspec.Fetch, _ string) (*tiers.Result, fault.Kind, error) {
	i := f.calls
	f.calls++
	if i >= len(f.results) {
		r := f.results[len(f.results)-1]
		return r.result, r.fault, r.err
	}
	r := f.results[i]
	return r.result, r.fault, r.err
}

func noBackoff(_ int) time.Duration { return 0 }

func TestFetchDispatchesToConfiguredTier(t *testing.T) {
	want := &tiers.Result{Status: 200, Body: []byte("ok")}
	local := &fakeTier{results: []fakeTierResult{{result: want, fault: fault.HTTP, err: nil}}}
	proxy := &fakeTier{results: []fakeTierResult{{err: errors.New("proxy should not be called")}}}

	f := fetch.NewFetcher(map[string]fetch.Tier{"local": local, "proxy": proxy}, 0, 1, noBackoff, nil)
	got, gotFault, err := f.Fetch(context.Background(), jobspec.Fetch{Use: "local"}, "https://a.test")

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	if gotFault != fault.HTTP {
		t.Fatalf("fault = %q, want %q", gotFault, fault.HTTP)
	}
	if proxy.calls != 0 {
		t.Fatalf("expected proxy tier never called, got %d calls", proxy.calls)
	}
}

func TestFetchUnknownTier(t *testing.T) {
	f := fetch.NewFetcher(map[string]fetch.Tier{}, 0, 1, noBackoff, nil)
	_, _, err := f.Fetch(context.Background(), jobspec.Fetch{Use: "missing"}, "https://a.test")

	if !errors.Is(err, fetch.ErrUnknownTier) {
		t.Fatalf("expected ErrUnknownTier, got %v", err)
	}
}

func TestFetchRetriesSameTierOnFailure(t *testing.T) {
	wantErr := errors.New("boom")
	tier := &fakeTier{results: []fakeTierResult{
		{err: wantErr},
		{err: wantErr},
		{result: &tiers.Result{Status: 200}, err: nil},
	}}
	proxy := &fakeTier{results: []fakeTierResult{{err: errors.New("proxy should never be called")}}}
	provider := &fakeTier{results: []fakeTierResult{{err: errors.New("provider should never be called")}}}

	f := fetch.NewFetcher(map[string]fetch.Tier{"local": tier, "proxy": proxy, "provider": provider}, 0, 3, noBackoff, nil)
	got, _, err := f.Fetch(context.Background(), jobspec.Fetch{Use: "local"}, "https://a.test")

	if err != nil {
		t.Fatalf("expected no error after the 3rd attempt succeeds, got %v", err)
	}
	if got == nil || got.Status != 200 {
		t.Fatalf("expected the successful 3rd attempt's result, got %+v", got)
	}
	if tier.calls != 3 {
		t.Fatalf("expected exactly 3 calls, got %d", tier.calls)
	}
	if proxy.calls != 0 || provider.calls != 0 {
		t.Fatalf("expected only the local tier ever called, got proxy=%d provider=%d", proxy.calls, provider.calls)
	}
}

func TestFetchGivesUpAfterRetriesExhausted(t *testing.T) {
	err1 := errors.New("boom-1")
	err2 := errors.New("boom-2")
	err3 := errors.New("boom-3")
	tier := &fakeTier{results: []fakeTierResult{{err: err1}, {err: err2}, {err: err3}}}
	proxy := &fakeTier{results: []fakeTierResult{{err: errors.New("proxy should never be called")}}}
	provider := &fakeTier{results: []fakeTierResult{{err: errors.New("provider should never be called")}}}

	f := fetch.NewFetcher(map[string]fetch.Tier{"local": tier, "proxy": proxy, "provider": provider}, 0, 3, noBackoff, nil)
	_, _, err := f.Fetch(context.Background(), jobspec.Fetch{Use: "local"}, "https://a.test")

	if !errors.Is(err, err3) {
		t.Fatalf("expected the last attempt's error (boom-3), got %v", err)
	}
	if tier.calls != 3 {
		t.Fatalf("expected exactly 3 calls (retries exhausted, no more, no fewer), got %d", tier.calls)
	}
	if proxy.calls != 0 || provider.calls != 0 {
		t.Fatalf("expected only the local tier ever called, got proxy=%d provider=%d", proxy.calls, provider.calls)
	}
}

func TestFetchSucceedsImmediatelyStopsRetrying(t *testing.T) {
	tier := &fakeTier{results: []fakeTierResult{
		{result: &tiers.Result{Status: 200}, err: nil},
		{err: errors.New("should never be reached")},
	}}

	f := fetch.NewFetcher(map[string]fetch.Tier{"local": tier}, 0, 3, noBackoff, nil)
	_, _, err := f.Fetch(context.Background(), jobspec.Fetch{Use: "local"}, "https://a.test")

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if tier.calls != 1 {
		t.Fatalf("expected exactly 1 call (succeeded immediately), got %d", tier.calls)
	}
}

func TestFetchWaitsBackoffBetweenAttempts(t *testing.T) {
	wantErr := errors.New("boom")
	tier := &fakeTier{results: []fakeTierResult{
		{err: wantErr},
		{err: wantErr},
		{result: &tiers.Result{Status: 200}, err: nil},
	}}

	var gotAttempts []int
	durations := map[int]time.Duration{1: 20 * time.Millisecond, 2: 60 * time.Millisecond}
	backoff := func(attempt int) time.Duration {
		gotAttempts = append(gotAttempts, attempt)
		return durations[attempt]
	}

	f := fetch.NewFetcher(map[string]fetch.Tier{"local": tier}, 0, 3, backoff, nil)
	start := time.Now()
	_, _, err := f.Fetch(context.Background(), jobspec.Fetch{Use: "local"}, "https://a.test")
	elapsed := time.Since(start)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	wantAttempts := []int{1, 2}
	if len(gotAttempts) != len(wantAttempts) {
		t.Fatalf("backoff called %d times with %v, want %d times with %v", len(gotAttempts), gotAttempts, len(wantAttempts), wantAttempts)
	}
	for i, a := range wantAttempts {
		if gotAttempts[i] != a {
			t.Fatalf("backoff call %d used attempt=%d, want %d", i, gotAttempts[i], a)
		}
	}
	if elapsed < 80*time.Millisecond {
		t.Fatalf("Fetch took %v, expected at least ~80ms (20ms + 60ms, the two returned durations actually slept)", elapsed)
	}
	if elapsed > 400*time.Millisecond {
		t.Fatalf("Fetch took %v, expected roughly 80ms — a hardcoded sleep ignoring backoff's return value, or some other timing bug, looks likely", elapsed)
	}
}

func TestFetchRetriesOnFaultWithNilError(t *testing.T) {
	tier := &fakeTier{results: []fakeTierResult{
		{result: &tiers.Result{Status: 429}, fault: fault.RateLimit, err: nil},
		{result: &tiers.Result{Status: 429}, fault: fault.RateLimit, err: nil},
		{result: &tiers.Result{Status: 200}, err: nil},
	}}

	f := fetch.NewFetcher(map[string]fetch.Tier{"local": tier}, 0, 3, noBackoff, nil)
	got, gotFault, err := f.Fetch(context.Background(), jobspec.Fetch{Use: "local"}, "https://a.test")

	if err != nil {
		t.Fatalf("expected no error after the 3rd attempt succeeds, got %v", err)
	}
	if got == nil || got.Status != 200 {
		t.Fatalf("expected the successful 3rd attempt's result, got %+v", got)
	}
	if gotFault != "" {
		t.Fatalf("expected no fault on the final successful result, got %q", gotFault)
	}
	if tier.calls != 3 {
		t.Fatalf("expected exactly 3 calls (retried on the fault-with-nil-error outcome twice), got %d", tier.calls)
	}
}

func TestFetchGivesUpAfterRetriesExhaustedOnFault(t *testing.T) {
	tier := &fakeTier{results: []fakeTierResult{
		{result: &tiers.Result{Status: 429}, fault: fault.RateLimit, err: nil},
	}}

	f := fetch.NewFetcher(map[string]fetch.Tier{"local": tier}, 0, 3, noBackoff, nil)
	got, gotFault, err := f.Fetch(context.Background(), jobspec.Fetch{Use: "local"}, "https://a.test")

	if err != nil {
		t.Fatalf("expected no Go error for a fault-only outcome, got %v", err)
	}
	if got == nil || got.Status != 429 {
		t.Fatalf("expected the last attempt's Result to be propagated, got %+v", got)
	}
	if gotFault != fault.RateLimit {
		t.Fatalf("fault = %q, want %q", gotFault, fault.RateLimit)
	}
	if tier.calls != 3 {
		t.Fatalf("expected exactly 3 calls (retries exhausted), got %d", tier.calls)
	}
}

func TestFetchRespectsContextCancellation(t *testing.T) {
	wantErr := errors.New("boom")
	tier := &fakeTier{results: []fakeTierResult{{err: wantErr}}}
	slowBackoff := func(_ int) time.Duration { return time.Hour }

	f := fetch.NewFetcher(map[string]fetch.Tier{"local": tier}, 0, 5, slowBackoff, nil)
	ctx, cancel := context.WithCancel(context.Background())

	done := make(chan error, 1)
	go func() {
		_, _, err := f.Fetch(ctx, jobspec.Fetch{Use: "local"}, "https://a.test")
		done <- err
	}()
	cancel()

	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled, got %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Fetch ignored context cancellation, likely blocked in backoff wait")
	}
}

type fakeThrottle struct {
	calls int
	err   error
}

func (f *fakeThrottle) Wait(_ context.Context) error {
	f.calls++
	return f.err
}

func TestFetchWaitsOnThrottleBeforeEveryAttempt(t *testing.T) {
	wantErr := errors.New("boom")
	tier := &fakeTier{results: []fakeTierResult{
		{err: wantErr},
		{err: wantErr},
		{result: &tiers.Result{Status: 200}, err: nil},
	}}
	throttle := &fakeThrottle{}

	f := fetch.NewFetcher(map[string]fetch.Tier{"local": tier}, 0, 3, noBackoff, throttle)
	_, _, err := f.Fetch(context.Background(), jobspec.Fetch{Use: "local"}, "https://a.test")

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if throttle.calls != 3 {
		t.Fatalf("throttle.Wait called %d times, want 3 (once per attempt, retries included)", throttle.calls)
	}
}

func TestFetchPropagatesThrottleErrorWithoutCallingTier(t *testing.T) {
	wantErr := errors.New("throttle context canceled")
	tier := &fakeTier{results: []fakeTierResult{{err: errors.New("tier should never be called")}}}
	throttle := &fakeThrottle{err: wantErr}

	f := fetch.NewFetcher(map[string]fetch.Tier{"local": tier}, 0, 3, noBackoff, throttle)
	_, _, err := f.Fetch(context.Background(), jobspec.Fetch{Use: "local"}, "https://a.test")

	if !errors.Is(err, wantErr) {
		t.Fatalf("expected the throttle's error, got %v", err)
	}
	if tier.calls != 0 {
		t.Fatalf("expected the tier never called once the throttle errors, got %d calls", tier.calls)
	}
}

func TestFetchWithNilThrottleNeverWaits(t *testing.T) {
	tier := &fakeTier{results: []fakeTierResult{{result: &tiers.Result{Status: 200}, err: nil}}}

	f := fetch.NewFetcher(map[string]fetch.Tier{"local": tier}, 0, 1, noBackoff, nil)
	_, _, err := f.Fetch(context.Background(), jobspec.Fetch{Use: "local"}, "https://a.test")

	if err != nil {
		t.Fatalf("expected no error with a nil throttle, got %v", err)
	}
}

func TestFetchSetsResultTierToTheConfiguredUseTier(t *testing.T) {
	local := &fakeTier{results: []fakeTierResult{{result: &tiers.Result{Status: 200}}}}
	f := fetch.NewFetcher(map[string]fetch.Tier{"local": local}, 0, 1, noBackoff, nil)

	result, kind, err := f.Fetch(context.Background(), jobspec.Fetch{Use: "local"}, "https://a.test")

	if err != nil || kind != "" {
		t.Fatalf("Fetch() = %v, %q, %v, want a clean success", result, kind, err)
	}
	if result.Tier != "local" {
		t.Fatalf("result.Tier = %q, want %q", result.Tier, "local")
	}
}

func TestFetchClimbsTheLadderOnFirstEscalatingFault(t *testing.T) {
	for _, k := range []fault.Kind{fault.Blocked, fault.Timeout, fault.RateLimit} {
		t.Run(string(k), func(t *testing.T) {
			local := &fakeTier{results: []fakeTierResult{{fault: k, err: errors.New(string(k))}}}
			proxy := &fakeTier{results: []fakeTierResult{{result: &tiers.Result{Status: 200}}}}
			f := fetch.NewFetcher(map[string]fetch.Tier{"local": local, "proxy": proxy}, 0, 3, noBackoff, nil)

			cfg := jobspec.Fetch{Use: "local", Ladder: jobspec.Ladder{Climb: true}, Proxy: "http://p.test"}
			result, kind, err := f.Fetch(context.Background(), cfg, "https://a.test")

			if err != nil || kind != "" {
				t.Fatalf("Fetch() = %v, %q, %v, want success after climbing to proxy", result, kind, err)
			}
			if result.Tier != "proxy" {
				t.Fatalf("result.Tier = %q, want %q", result.Tier, "proxy")
			}
			if local.calls != 1 || proxy.calls != 1 {
				t.Fatalf("local calls = %d, proxy calls = %d, want 1 and 1 -- retries=3, but %s with a tier above must escalate at once", local.calls, proxy.calls, k)
			}
		})
	}
}

func TestFetchNetworkErrorRetriesSameTierAndNeverEscalates(t *testing.T) {
	local := &fakeTier{results: []fakeTierResult{{fault: fault.Network, err: errors.New("connection refused")}}}
	proxy := &fakeTier{results: []fakeTierResult{{result: &tiers.Result{Status: 200}}}}
	f := fetch.NewFetcher(map[string]fetch.Tier{"local": local, "proxy": proxy}, 0, 3, noBackoff, nil)

	cfg := jobspec.Fetch{Use: "local", Ladder: jobspec.Ladder{Climb: true}, Proxy: "http://p.test"}
	_, kind, err := f.Fetch(context.Background(), cfg, "https://a.test")

	if kind != fault.Network || err == nil {
		t.Fatalf("Fetch() kind = %q, err = %v, want fault.Network from local", kind, err)
	}
	if local.calls != 3 {
		t.Fatalf("local.calls = %d, want 3 -- network errors keep their same-tier retries", local.calls)
	}
	if proxy.calls != 0 {
		t.Fatalf("proxy.calls = %d, want 0 -- fault.Network never escalates", proxy.calls)
	}
}

func TestFetchEscalatesOnBlockAfterEarlierNetworkError(t *testing.T) {
	local := &fakeTier{results: []fakeTierResult{
		{fault: fault.Network, err: errors.New("connection reset")},
		{fault: fault.Blocked, err: errors.New("blocked")},
	}}
	proxy := &fakeTier{results: []fakeTierResult{{result: &tiers.Result{Status: 200}}}}
	f := fetch.NewFetcher(map[string]fetch.Tier{"local": local, "proxy": proxy}, 0, 3, noBackoff, nil)

	cfg := jobspec.Fetch{Use: "local", Ladder: jobspec.Ladder{Climb: true}, Proxy: "http://p.test"}
	result, kind, err := f.Fetch(context.Background(), cfg, "https://a.test")

	if err != nil || kind != "" {
		t.Fatalf("Fetch() = %v, %q, %v, want success after climbing to proxy", result, kind, err)
	}
	if local.calls != 2 || proxy.calls != 1 {
		t.Fatalf("local calls = %d, proxy calls = %d, want 2 and 1 -- the block on attempt 2 escalates without using attempt 3", local.calls, proxy.calls)
	}
}

func TestFetchDoesNotBackOffBeforeEscalating(t *testing.T) {
	local := &fakeTier{results: []fakeTierResult{{fault: fault.Blocked, err: errors.New("blocked")}}}
	proxy := &fakeTier{results: []fakeTierResult{{result: &tiers.Result{Status: 200}}}}
	var gotAttempts []int
	backoff := func(attempt int) time.Duration {
		gotAttempts = append(gotAttempts, attempt)
		return 0
	}
	f := fetch.NewFetcher(map[string]fetch.Tier{"local": local, "proxy": proxy}, 0, 3, backoff, nil)

	cfg := jobspec.Fetch{Use: "local", Ladder: jobspec.Ladder{Climb: true}, Proxy: "http://p.test"}
	if _, _, err := f.Fetch(context.Background(), cfg, "https://a.test"); err != nil {
		t.Fatalf("Fetch(): %v", err)
	}
	if len(gotAttempts) != 0 {
		t.Fatalf("backoff called with %v, want no calls -- escalating moves to the next tier without waiting", gotAttempts)
	}
}

func TestFetchMiddleRungEscalatesOnFirstFaultToo(t *testing.T) {
	local := &fakeTier{results: []fakeTierResult{{fault: fault.Blocked, err: errors.New("local blocked")}}}
	proxy := &fakeTier{results: []fakeTierResult{{fault: fault.Blocked, err: errors.New("proxy blocked")}}}
	provider := &fakeTier{results: []fakeTierResult{{result: &tiers.Result{Status: 200}}}}
	f := fetch.NewFetcher(map[string]fetch.Tier{"local": local, "proxy": proxy, "provider": provider}, 0, 3, noBackoff, nil)

	cfg := jobspec.Fetch{Use: "local", Ladder: jobspec.Ladder{Climb: true}, Proxy: "http://p.test", Name: "someProvider"}
	result, kind, err := f.Fetch(context.Background(), cfg, "https://a.test")

	if err != nil || kind != "" {
		t.Fatalf("Fetch() = %v, %q, %v, want success from provider", result, kind, err)
	}
	if result.Tier != "provider" {
		t.Fatalf("result.Tier = %q, want %q", result.Tier, "provider")
	}
	if local.calls != 1 || proxy.calls != 1 || provider.calls != 1 {
		t.Fatalf("local, proxy, provider calls = %d, %d, %d, want 1, 1, 1", local.calls, proxy.calls, provider.calls)
	}
}

func TestFetchStopsOnNonEscalatingFaultKind(t *testing.T) {
	local := &fakeTier{results: []fakeTierResult{{fault: fault.Auth, err: errors.New("bad credential")}}}
	proxy := &fakeTier{results: []fakeTierResult{{result: &tiers.Result{Status: 200}}}}
	f := fetch.NewFetcher(map[string]fetch.Tier{"local": local, "proxy": proxy}, 0, 1, noBackoff, nil)

	cfg := jobspec.Fetch{Use: "local", Ladder: jobspec.Ladder{Climb: true}, Proxy: "http://p.test"}
	_, kind, err := f.Fetch(context.Background(), cfg, "https://a.test")

	if kind != fault.Auth || err == nil {
		t.Fatalf("Fetch() kind = %q, err = %v, want fault.Auth and a non-nil error, no escalation", kind, err)
	}
	if proxy.calls != 0 {
		t.Fatalf("proxy.calls = %d, want 0 -- fault.Auth must never escalate", proxy.calls)
	}
}

func TestFetchDoesNotRetryOnProviderCap(t *testing.T) {
	provider := &fakeTier{results: []fakeTierResult{{fault: fault.ProviderCap, err: errors.New("cap reached")}}}
	backoffCalls := 0
	backoff := func(_ int) time.Duration { backoffCalls++; return 0 }
	f := fetch.NewFetcher(map[string]fetch.Tier{"provider": provider}, 0, 3, backoff, nil)

	result, kind, err := f.Fetch(context.Background(), jobspec.Fetch{Use: "provider", Name: "acme"}, "https://a.test")

	if kind != fault.ProviderCap || err == nil {
		t.Fatalf("Fetch() kind = %q, err = %v, want fault.ProviderCap and a non-nil error", kind, err)
	}
	if provider.calls != 1 || backoffCalls != 0 {
		t.Fatalf("provider.calls = %d, backoff calls = %d, want 1 and 0 -- a spent cap is never retried", provider.calls, backoffCalls)
	}
	if result == nil || result.Reason != string(fault.ProviderCap) {
		t.Fatalf("result = %+v, want a result with reason %q", result, fault.ProviderCap)
	}
}

type selfThrottledTier struct {
	fakeTier
	self bool
}

func (s *selfThrottledTier) ThrottlesItself() bool { return s.self }

func TestFetchLeavesThrottlingToASelfThrottledTier(t *testing.T) {
	for _, self := range []bool{true, false} {
		tier := &selfThrottledTier{fakeTier: fakeTier{results: []fakeTierResult{{result: &tiers.Result{Status: 200}}}}, self: self}
		throttle := &fakeThrottle{}
		f := fetch.NewFetcher(map[string]fetch.Tier{"provider": tier}, 0, 3, noBackoff, throttle)

		if _, kind, err := f.Fetch(context.Background(), jobspec.Fetch{Use: "provider", Name: "acme"}, "https://a.test"); err != nil || kind != "" {
			t.Fatalf("self=%v: Fetch() kind = %q, err = %v, want success", self, kind, err)
		}
		want := 1
		if self {
			want = 0
		}
		if throttle.calls != want {
			t.Errorf("self=%v: fetcher throttle calls = %d, want %d", self, throttle.calls, want)
		}
	}
}

func TestFetchOnlyTheLastRungGetsTheFullRetryBudget(t *testing.T) {
	local := &fakeTier{results: []fakeTierResult{{fault: fault.Blocked, err: errors.New("local blocked")}}}
	proxy := &fakeTier{results: []fakeTierResult{{fault: fault.Blocked, err: errors.New("proxy blocked")}}}
	f := fetch.NewFetcher(map[string]fetch.Tier{"local": local, "proxy": proxy}, 0, 3, noBackoff, nil)

	cfg := jobspec.Fetch{Use: "local", Ladder: jobspec.Ladder{Climb: true}, Proxy: "http://p.test"}
	_, kind, err := f.Fetch(context.Background(), cfg, "https://a.test")

	if kind != fault.Blocked || err == nil || err.Error() != "proxy blocked" {
		t.Fatalf("Fetch() kind = %q, err = %v, want fault.Blocked from proxy", kind, err)
	}
	if local.calls != 1 {
		t.Fatalf("local.calls = %d, want 1 -- a blocked rung with a tier above it escalates on the first block", local.calls)
	}
	if proxy.calls != 3 {
		t.Fatalf("proxy.calls = %d, want 3 -- the last rung keeps its full retries=3 budget", proxy.calls)
	}
}

func TestFetchLadderNeverDropsTheStartingTier(t *testing.T) {
	proxy := &fakeTier{results: []fakeTierResult{{result: &tiers.Result{Status: 200}}}}
	provider := &fakeTier{results: []fakeTierResult{{err: errors.New("provider should never be called")}}}
	f := fetch.NewFetcher(map[string]fetch.Tier{"proxy": proxy, "provider": provider}, 0, 1, noBackoff, nil)

	cfg := jobspec.Fetch{Use: "proxy", Ladder: jobspec.Ladder{Climb: true}, Name: "someProvider"}
	result, kind, err := f.Fetch(context.Background(), cfg, "https://a.test")

	if err != nil || kind != "" {
		t.Fatalf("Fetch() = %v, %q, %v, want success from the starting tier", result, kind, err)
	}
	if proxy.calls != 1 {
		t.Fatalf("proxy.calls = %d, want 1 -- the starting tier must never be dropped by the presence check", proxy.calls)
	}
	if provider.calls != 0 {
		t.Fatalf("provider.calls = %d, want 0", provider.calls)
	}
}

func TestFetchWithoutLadderRunsExactlyTheOldSingleTierPath(t *testing.T) {
	local := &fakeTier{results: []fakeTierResult{{fault: fault.Blocked, err: errors.New("blocked")}}}
	proxy := &fakeTier{results: []fakeTierResult{{result: &tiers.Result{Status: 200}}}}
	f := fetch.NewFetcher(map[string]fetch.Tier{"local": local, "proxy": proxy}, 0, 1, noBackoff, nil)

	cfg := jobspec.Fetch{Use: "local", Proxy: "http://p.test"}
	_, kind, err := f.Fetch(context.Background(), cfg, "https://a.test")

	if kind != fault.Blocked || err == nil {
		t.Fatalf("Fetch() kind = %q, err = %v, want fault.Blocked returned directly -- Ladder is false, must never escalate", kind, err)
	}
	if proxy.calls != 0 {
		t.Fatalf("proxy.calls = %d, want 0 -- Ladder is false", proxy.calls)
	}
}

func stepClock(step time.Duration) func() time.Time {
	t := time.Unix(0, 0)
	return func() time.Time {
		t = t.Add(step)
		return t
	}
}

type waitingTier struct {
	fakeTier
	wait time.Duration
}

func (w *waitingTier) Fetch(ctx context.Context, cfg jobspec.Fetch, url string) (*tiers.Result, fault.Kind, error) {
	tiers.RecordWait(ctx, w.wait)
	return w.fakeTier.Fetch(ctx, cfg, url)
}

func TestFetchAttemptDurationExcludesRecordedWait(t *testing.T) {
	cases := []struct {
		name string
		wait time.Duration
		want time.Duration
	}{
		{name: "no wait", wait: 0, want: time.Second},
		{name: "wait is subtracted", wait: 400 * time.Millisecond, want: 600 * time.Millisecond},
		{name: "never negative", wait: 5 * time.Second, want: 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			tier := &waitingTier{fakeTier: fakeTier{results: []fakeTierResult{{result: &tiers.Result{Status: 200}}}}, wait: c.wait}
			f := fetch.NewFetcher(map[string]fetch.Tier{"provider": tier}, 0, 1, noBackoff, nil)
			fetch.SetNow(f, stepClock(time.Second))

			result, _, err := f.Fetch(context.Background(), jobspec.Fetch{Use: "provider", Name: "acme"}, "https://a.test")
			if err != nil {
				t.Fatalf("Fetch: %v", err)
			}
			if len(result.Attempts) != 1 || result.Attempts[0].Duration != c.want {
				t.Fatalf("attempts = %+v, want one attempt of %v", result.Attempts, c.want)
			}
		})
	}
}

func TestFetchRecordsAttempts(t *testing.T) {
	ok := func(status int) fakeTierResult {
		return fakeTierResult{result: &tiers.Result{Status: status, Body: []byte("ok")}}
	}
	failed := func(status int, kind fault.Kind) fakeTierResult {
		return fakeTierResult{result: &tiers.Result{Status: status, Reason: fmt.Sprintf("status-%d", status)}, fault: kind, err: errors.New("failed")}
	}
	timeout := fakeTierResult{fault: fault.Timeout, err: context.DeadlineExceeded}

	cases := []struct {
		name         string
		cfg          jobspec.Fetch
		retries      int
		local, proxy []fakeTierResult
		wantKind     fault.Kind
		wantTier     string
		wantReason   string
		wantAttempts []tiers.Attempt
	}{
		{
			name:         "success on the first try",
			cfg:          jobspec.Fetch{Use: "local"},
			retries:      3,
			local:        []fakeTierResult{ok(200)},
			wantTier:     "local",
			wantAttempts: []tiers.Attempt{{Tier: "local", Status: 200, Duration: 10 * time.Millisecond}},
		},
		{
			name:     "retries on the same tier",
			cfg:      jobspec.Fetch{Use: "local"},
			retries:  3,
			local:    []fakeTierResult{failed(500, fault.HTTP), failed(500, fault.HTTP), ok(200)},
			wantTier: "local",
			wantAttempts: []tiers.Attempt{
				{Tier: "local", Status: 500, Reason: "status-500", Kind: fault.HTTP, Duration: 10 * time.Millisecond},
				{Tier: "local", Status: 500, Reason: "status-500", Kind: fault.HTTP, Duration: 10 * time.Millisecond},
				{Tier: "local", Status: 200, Duration: 10 * time.Millisecond},
			},
		},
		{
			name:     "ladder from a blocked local to proxy",
			cfg:      jobspec.Fetch{Use: "local", Ladder: jobspec.Ladder{Climb: true}, Proxy: "http://proxy.test"},
			retries:  3,
			local:    []fakeTierResult{failed(403, fault.Blocked)},
			proxy:    []fakeTierResult{ok(200)},
			wantTier: "proxy",
			wantAttempts: []tiers.Attempt{
				{Tier: "local", Status: 403, Reason: "status-403", Kind: fault.Blocked, Duration: 10 * time.Millisecond},
				{Tier: "proxy", Status: 200, Duration: 10 * time.Millisecond},
			},
		},
		{
			name:       "timeout without a tier result still returns a result",
			cfg:        jobspec.Fetch{Use: "local"},
			retries:    1,
			local:      []fakeTierResult{timeout},
			wantKind:   fault.Timeout,
			wantTier:   "local",
			wantReason: "timeout",
			wantAttempts: []tiers.Attempt{
				{Tier: "local", Reason: "timeout", Kind: fault.Timeout, Duration: 10 * time.Millisecond},
			},
		},
		{
			name:       "every rung fails",
			cfg:        jobspec.Fetch{Use: "local", Ladder: jobspec.Ladder{Climb: true}, Proxy: "http://proxy.test"},
			retries:    2,
			local:      []fakeTierResult{timeout},
			proxy:      []fakeTierResult{failed(403, fault.Blocked), failed(429, fault.RateLimit)},
			wantKind:   fault.RateLimit,
			wantTier:   "proxy",
			wantReason: "status-429",
			wantAttempts: []tiers.Attempt{
				{Tier: "local", Reason: "timeout", Kind: fault.Timeout, Duration: 10 * time.Millisecond},
				{Tier: "proxy", Status: 403, Reason: "status-403", Kind: fault.Blocked, Duration: 10 * time.Millisecond},
				{Tier: "proxy", Status: 429, Reason: "status-429", Kind: fault.RateLimit, Duration: 10 * time.Millisecond},
			},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ts := map[string]fetch.Tier{"local": &fakeTier{results: c.local}}
			if c.proxy != nil {
				ts["proxy"] = &fakeTier{results: c.proxy}
			}
			f := fetch.NewFetcher(ts, 0, c.retries, noBackoff, nil)
			fetch.SetNow(f, stepClock(10*time.Millisecond))

			got, gotKind, _ := f.Fetch(context.Background(), c.cfg, "https://a.test")
			if gotKind != c.wantKind {
				t.Errorf("kind = %q, want %q", gotKind, c.wantKind)
			}
			if got == nil {
				t.Fatal("result = nil, want a result carrying the attempts")
			}
			if got.Tier != c.wantTier || got.Reason != c.wantReason {
				t.Errorf("tier, reason = %q, %q, want %q, %q", got.Tier, got.Reason, c.wantTier, c.wantReason)
			}
			if !slices.Equal(got.Attempts, c.wantAttempts) {
				t.Errorf("attempts =\n  %+v\nwant\n  %+v", got.Attempts, c.wantAttempts)
			}
		})
	}
}

func pageServer(t *testing.T, body string) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv, &hits
}

const (
	pageWithPrice    = `<html><body><h1>Blue kettle</h1><span class="price">9.99</span><p>Enough visible text for the near-empty check.</p></body></html>`
	pageWithoutPrice = `<html><body><h1>Checking your browser</h1><p>Enough visible text for the near-empty check, but no price.</p></body></html>`
)

func TestFetchLadderEscalatesOnExpectMiss(t *testing.T) {
	srv, hits := pageServer(t, pageWithoutPrice)
	proxy := &fakeTier{results: []fakeTierResult{{result: &tiers.Result{Status: 200}}}}
	f := fetch.NewFetcher(map[string]fetch.Tier{"local": &tiers.Local{Client: srv.Client()}, "proxy": proxy}, 0, 3, noBackoff, nil)

	cfg := jobspec.Fetch{Use: "local", Ladder: jobspec.Ladder{Climb: true}, Proxy: "http://p.test", Profile: "chrome", Expect: ".price"}
	result, kind, err := f.Fetch(context.Background(), cfg, srv.URL)

	if err != nil || kind != "" {
		t.Fatalf("Fetch() = %v, %q, %v, want success after climbing to proxy", result, kind, err)
	}
	if hits.Load() != 1 || proxy.calls != 1 {
		t.Fatalf("local hits = %d, proxy calls = %d, want 1 and 1 -- an expect miss must escalate at once", hits.Load(), proxy.calls)
	}
	if result.Tier != "proxy" {
		t.Errorf("result.Tier = %q, want %q", result.Tier, "proxy")
	}
	if len(result.Attempts) != 2 || result.Attempts[0].Reason != "expect" || result.Attempts[0].Kind != fault.Blocked {
		t.Errorf("attempts = %+v, want 2, the first blocked with reason \"expect\"", result.Attempts)
	}
}

func TestFetchExpectMatchSucceedsOnFirstTier(t *testing.T) {
	srv, hits := pageServer(t, pageWithPrice)
	proxy := &fakeTier{results: []fakeTierResult{{result: &tiers.Result{Status: 200}}}}
	f := fetch.NewFetcher(map[string]fetch.Tier{"local": &tiers.Local{Client: srv.Client()}, "proxy": proxy}, 0, 3, noBackoff, nil)

	cfg := jobspec.Fetch{Use: "local", Ladder: jobspec.Ladder{Climb: true}, Proxy: "http://p.test", Profile: "chrome", Expect: ".price"}
	result, kind, err := f.Fetch(context.Background(), cfg, srv.URL)

	if err != nil || kind != "" {
		t.Fatalf("Fetch() = %v, %q, %v, want success on local", result, kind, err)
	}
	if hits.Load() != 1 || proxy.calls != 0 {
		t.Fatalf("local hits = %d, proxy calls = %d, want 1 and 0", hits.Load(), proxy.calls)
	}
	if result.Tier != "local" || len(result.Attempts) != 1 {
		t.Errorf("tier = %q, attempts = %+v, want local with a single attempt", result.Tier, result.Attempts)
	}
}

func TestFetchExpectMissWithoutLadderRetriesThenFails(t *testing.T) {
	srv, hits := pageServer(t, pageWithoutPrice)
	f := fetch.NewFetcher(map[string]fetch.Tier{"local": &tiers.Local{Client: srv.Client()}}, 0, 3, noBackoff, nil)

	cfg := jobspec.Fetch{Use: "local", Profile: "chrome", Expect: ".price"}
	result, kind, err := f.Fetch(context.Background(), cfg, srv.URL)

	if kind != fault.Blocked || err == nil {
		t.Fatalf("Fetch() = %q, %v, want blocked with an error", kind, err)
	}
	if hits.Load() != 3 {
		t.Errorf("hits = %d, want 3 -- the last tier retries an expect miss like any blocked", hits.Load())
	}
	if result == nil || result.Reason != "expect" {
		t.Errorf("result = %+v, want reason \"expect\"", result)
	}
}

func TestFetchWalksTheStepsInTheirOrder(t *testing.T) {
	blocked := fakeTierResult{result: &tiers.Result{Status: 403, Reason: "status-403"}, fault: fault.Blocked, err: errors.New("blocked")}
	provider := &fakeTier{results: []fakeTierResult{blocked}}
	local := &fakeTier{results: []fakeTierResult{blocked}}
	browser := &fakeTier{results: []fakeTierResult{{result: &tiers.Result{Status: 200}}}}
	proxy := &fakeTier{results: []fakeTierResult{{result: &tiers.Result{Status: 200}}}}
	f := fetch.NewFetcher(map[string]fetch.Tier{"provider": provider, "local": local, "local+chrome": browser, "proxy": proxy}, 0, 3, noBackoff, nil)

	cfg := jobspec.Fetch{Proxy: "http://p.test", Ladder: jobspec.Ladder{Steps: []jobspec.Step{
		{Route: "provider", Provider: "acme"}, {Route: "provider", Provider: "beta", Render: true}, {Route: "local"}, {Route: "local", Browser: "chrome"}, {Route: "proxy"},
	}}}
	result, kind, err := f.Fetch(context.Background(), cfg, "https://a.test")

	if err != nil || kind != "" {
		t.Fatalf("Fetch() = %v, %q, %v, want success from local+chrome", result, kind, err)
	}
	if result.Tier != "local" || result.Step != "local+chrome" {
		t.Errorf("served by tier %q, step %q; want local, local+chrome", result.Tier, result.Step)
	}
	var got []string
	for _, a := range result.Attempts {
		got = append(got, a.Tier+" "+a.Step)
	}
	want := []string{"provider provider+acme", "provider provider+beta+render", "local local", "local local+chrome"}
	if !slices.Equal(got, want) {
		t.Errorf("attempts = %q, want %q", got, want)
	}
	if proxy.calls != 0 {
		t.Errorf("proxy.calls = %d, want 0 after a success", proxy.calls)
	}
}
