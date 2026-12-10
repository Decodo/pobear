// Package tiers implements the three fetch tiers fetcher can dispatch to:
// local, proxy, and provider. Each tier also decides whether a response
// counts as success: block signals, the near-empty check, or fetch.expect
// in its place. See docs/JOB_SPEC_REFERENCE.md §4.
package tiers
