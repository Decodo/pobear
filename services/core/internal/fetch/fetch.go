package fetch

import (
	"context"
	"errors"
	"time"

	"github.com/Decodo/pobear/pkg/fault"
	"github.com/Decodo/pobear/pkg/jobspec"
	"github.com/Decodo/pobear/services/core/internal/fetch/tiers"
)

type Tier interface {
	Fetch(ctx context.Context, cfg jobspec.Fetch, target string) (*tiers.Result, fault.Kind, error)
}

type selfThrottler interface {
	ThrottlesItself() bool
}

type Throttler interface {
	Wait(ctx context.Context) error
}

var ErrUnknownTier = errors.New("fetch: unknown tier")

type Fetcher struct {
	tiers    map[string]Tier
	retries  int
	backoff  func(attempt int) time.Duration
	throttle Throttler
	sem      chan struct{}
	now      func() time.Time

	OnAttempt func(step jobspec.Step, kind fault.Kind, err error)
}

func NewFetcher(ts map[string]Tier, concurrency, retries int, backoff func(attempt int) time.Duration, throttle Throttler) *Fetcher {
	f := &Fetcher{tiers: ts, retries: retries, backoff: backoff, throttle: throttle, now: time.Now}
	if concurrency > 0 {
		f.sem = make(chan struct{}, concurrency)
	}
	return f
}

func (f *Fetcher) Fetch(ctx context.Context, cfg jobspec.Fetch, target string) (*tiers.Result, fault.Kind, error) {
	release, err := f.acquire(ctx)
	if err != nil {
		return nil, "", err
	}
	defer release()

	var result *tiers.Result
	var kind fault.Kind
	var attempts []tiers.Attempt

	steps := cfg.Steps()
	for i, step := range steps {
		tier, ok := f.tiers[tierKey(step)]
		if !ok {
			return nil, "", ErrUnknownTier
		}

		hasNext := i < len(steps)-1
		var rung []tiers.Attempt
		result, kind, rung, err = f.fetchTierWithRetries(ctx, step, tier, cfg.ForStep(step), target, hasNext)
		stepName := ""
		if len(cfg.Ladder.Steps) > 0 {
			stepName = step.String()
		}
		for i := range rung {
			rung[i].Step = stepName
		}
		attempts = append(attempts, rung...)
		if result == nil && kind != "" {
			result = &tiers.Result{}
		}
		if result != nil {
			result.Tier, result.Step = step.Route, stepName
			result.Attempts = attempts
			if result.Reason == "" {
				result.Reason = string(kind)
			}
		}
		if err == nil && kind == "" {
			return result, kind, nil
		}
		if !escalates(kind) {
			return result, kind, err
		}
	}
	return result, kind, err
}

func (f *Fetcher) fetchTierWithRetries(ctx context.Context, step jobspec.Step, tier Tier, cfg jobspec.Fetch, target string, hasNext bool) (result *tiers.Result, kind fault.Kind, attempts []tiers.Attempt, err error) {
	retries := max(f.retries, 1)

	for attempt := 1; attempt <= retries; attempt++ {
		if f.throttle != nil && !throttlesItself(tier) {
			if err := f.throttle.Wait(ctx); err != nil {
				return nil, "", attempts, err
			}
		}

		var waited time.Duration
		start := f.now()
		result, kind, err = tier.Fetch(tiers.WithWaitRecorder(ctx, &waited), cfg, target)
		if f.OnAttempt != nil {
			f.OnAttempt(step, kind, err)
		}
		attempts = append(attempts, newAttempt(step.Route, result, kind, max(f.now().Sub(start)-waited, 0)))

		if err == nil && kind == "" {
			return result, kind, attempts, nil
		}
		if attempt == retries || kind == fault.ProviderCap || (hasNext && escalates(kind)) {
			return result, kind, attempts, err
		}
		if err := f.waitBackoff(ctx, attempt); err != nil {
			return nil, "", attempts, err
		}
	}

	return result, kind, attempts, err
}

func throttlesItself(tier Tier) bool {
	t, ok := tier.(selfThrottler)
	return ok && t.ThrottlesItself()
}

func newAttempt(tierName string, result *tiers.Result, kind fault.Kind, d time.Duration) tiers.Attempt {
	a := tiers.Attempt{Tier: tierName, Kind: kind, Duration: d}
	if result != nil {
		a.Status = result.Status
		a.Reason = result.Reason
	}
	if a.Reason == "" {
		a.Reason = string(kind)
	}
	return a
}

func tierKey(step jobspec.Step) string {
	if step.Browser != "" {
		return step.String()
	}
	return step.Route
}

func escalates(k fault.Kind) bool {
	return k == fault.Blocked || k == fault.RateLimit || k == fault.Timeout
}

func (f *Fetcher) acquire(ctx context.Context) (release func(), err error) {
	if f.sem == nil {
		return func() {}, nil
	}
	select {
	case f.sem <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return func() { <-f.sem }, nil
}

func (f *Fetcher) waitBackoff(ctx context.Context, attempt int) error {
	timer := time.NewTimer(f.backoff(attempt))
	select {
	case <-ctx.Done():
		timer.Stop()
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
