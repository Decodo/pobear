package core

import (
	"maps"
	"sync"

	"github.com/Decodo/pobear/pkg/fault"
	"github.com/Decodo/pobear/pkg/jobresult"
	"github.com/Decodo/pobear/pkg/jobspec"
	"github.com/Decodo/pobear/services/core/internal/fetch/tiers"
)

type usageCounter struct {
	mu            sync.Mutex
	requests      map[jobresult.Request]int
	browserFailed bool
}

func newUsageCounter() *usageCounter {
	return &usageCounter{requests: map[jobresult.Request]int{}}
}

func (u *usageCounter) attempt(step jobspec.Step, kind fault.Kind, err error) {
	if tiers.NothingSent(err) || (kind == "" && err != nil) {
		return
	}
	name := step.Route
	if step.Browser != "" {
		name += "_headless"
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	u.requests[jobresult.Request{Step: name, Result: attemptResult(kind)}]++
}

func (u *usageCounter) browserDidNotStart() {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.browserFailed = true
}

func (u *usageCounter) usage(features []jobresult.Feature) jobresult.Usage {
	u.mu.Lock()
	defer u.mu.Unlock()
	return jobresult.Usage{Requests: maps.Clone(u.requests), Features: features, BrowserFailed: u.browserFailed}
}

func attemptResult(kind fault.Kind) string {
	switch kind {
	case "":
		return "success"
	case fault.Blocked:
		return "blocked"
	case fault.RateLimit:
		return "rate_limit"
	case fault.Timeout:
		return "timeout"
	default:
		return "other"
	}
}

func featuresOf(cfg jobspec.Fetch, manifests manifestLookup) []jobresult.Feature {
	used := map[jobresult.Feature]bool{
		jobresult.FeatureLadder: cfg.Ladder.Climb || len(cfg.Ladder.Steps) > 0,
		jobresult.FeatureExpect: cfg.Expect != "",
	}
	for _, step := range cfg.Steps() {
		if step.Browser != "" {
			used[jobresult.FeatureHeadless] = true
		}
		if step.Route != "provider" {
			continue
		}
		if m, ok := manifests.Lookup(step.Provider); ok && m.Custom {
			used[jobresult.FeatureProviderCustom] = true
		} else if ok {
			used[jobresult.FeatureProviderBuiltin] = true
		}
	}

	var features []jobresult.Feature
	for _, f := range []jobresult.Feature{
		jobresult.FeatureHeadless, jobresult.FeatureLadder, jobresult.FeatureProviderBuiltin,
		jobresult.FeatureProviderCustom, jobresult.FeatureExpect,
	} {
		if used[f] {
			features = append(features, f)
		}
	}
	return features
}
