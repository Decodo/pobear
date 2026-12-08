// Package fetch dispatches a job's fetch to the tier fetch.use selects
// (local, proxy, or provider) and owns concurrency, rate limiting, and
// retries. With fetch.ladder it also escalates through the configured
// tiers above fetch.use: blocked, rateLimit and timeout move up at once
// when a tier above exists, providerCap (a spent limits.maxProviderRequests)
// fails at once, and everything else retries the same tier.
// See docs/JOB_SPEC_REFERENCE.md §4 for the rule.
package fetch
