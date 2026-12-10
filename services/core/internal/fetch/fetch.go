package fetch

import (
	"context"
	"errors"
	"slices"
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

	ladder := ladderFor(cfg)
	for i, tierName := range ladder {
		tier, ok := f.tiers[tierName]
		if !ok {
			return nil, "", ErrUnknownTier
		}

		hasNext := i < len(ladder)-1
		var rung []tiers.Attempt
		result, kind, rung, err = f.fetchTierWithRetries(ctx, tierName, tier, cfg, target, hasNext)
		attempts = append(attempts, rung...)
		if result == nil && kind != "" {
			result = &tiers.Result{}
		}
		if result != nil {
			result.Tier = tierName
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

func (f *Fetcher) fetchTierWithRetries(ctx context.Context, tierName string, tier Tier, cfg jobspec.Fetch, target string, hasNext bool) (result *tiers.Result, kind fault.Kind, attempts []tiers.Attempt, err error) {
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
		attempts = append(attempts, newAttempt(tierName, result, kind, max(f.now().Sub(start)-waited, 0)))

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

func ladderFor(cfg jobspec.Fetch) []string {
	if !cfg.Ladder {
		return []string{cfg.Use}
	}
	start := slices.Index(jobspec.FetchTierOrder, cfg.Use)
	if start < 0 {
		return []string{cfg.Use}
	}
	var ladder []string
	for _, t := range jobspec.FetchTierOrder[start:] {
		if configured(cfg, t) {
			ladder = append(ladder, t)
		}
	}
	return ladder
}

// configured reports whether tier has what it needs to be used as a rung on
// the ladder. It's only ever called for tiers at or above cfg.Use (see
// ladderFor), so tier == "local" always takes the tier == cfg.Use branch --
// local needs no fields of its own to be configured.
func configured(cfg jobspec.Fetch, tier string) bool {
	if tier == cfg.Use {
		return true
	}
	switch tier {
	case "proxy":
		return cfg.Proxy != ""
	case "provider":
		return cfg.Name != ""
	default:
		return false
	}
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
