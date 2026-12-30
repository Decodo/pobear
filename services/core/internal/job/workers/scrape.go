package workers

import (
	"context"
	"errors"
	"slices"

	"github.com/Decodo/pobear/pkg/fault"
	"github.com/Decodo/pobear/pkg/jobresult"
	"github.com/Decodo/pobear/pkg/jobspec"
	"github.com/Decodo/pobear/services/core/internal/fetch/tiers"
	"github.com/Decodo/pobear/services/core/internal/sink/sinks"
)

type Fetcher interface {
	Fetch(ctx context.Context, cfg jobspec.Fetch, target string) (*tiers.Result, fault.Kind, error)
}

type Stager interface {
	Run(ctx context.Context, body []byte, cfgs []jobspec.Stage) (data map[string]any, err error)
}

type Sinker interface {
	Write(ctx context.Context, item sinks.Item) error
}

type LinkExtractor interface {
	Extract(body []byte, baseURL string) []string
}

type EmitGate func(finalURL string) (reason string, blocked bool)

type FetchError struct {
	Tier     string
	Step     string
	Status   int
	Reason   string
	Attempts []jobresult.Attempt
	Err      error
}

func (e *FetchError) Error() string { return e.Err.Error() }

func (e *FetchError) Unwrap() error { return e.Err }

type Scrape struct {
	fetcher Fetcher
	stager  Stager
	sinker  Sinker
	links   LinkExtractor
}

func NewScrape(f Fetcher, st Stager, sk Sinker, le LinkExtractor) *Scrape {
	return &Scrape{fetcher: f, stager: st, sinker: sk, links: le}
}

func (s *Scrape) Run(ctx context.Context, spec *jobspec.Spec, target, parentURL string, depth int, gate EmitGate) (links []string, blockedReason string, kind fault.Kind, err error) {
	result, fetchKind, fetchErr := s.fetcher.Fetch(ctx, spec.Fetch, target)
	if errors.Is(fetchErr, tiers.ErrRedirectBlocked) {
		return nil, tiers.ErrRedirectBlocked.Error(), "", nil
	}
	if fetchErr != nil || fetchKind != "" {
		if result != nil {
			fetchErr = &FetchError{
				Tier:     result.Tier,
				Step:     result.Step,
				Status:   result.Status,
				Reason:   result.Reason,
				Attempts: toAttempts(result.Attempts),
				Err:      fault.WithSteps(stepsTried(result.Attempts), fault.WithReason(result.Reason, fetchErr)),
			}
		}
		return nil, "", fetchKind, fetchErr
	}

	if gate != nil && result.FinalURL != target {
		if reason, blocked := gate(result.FinalURL); blocked {
			return nil, reason, "", nil
		}
	}

	data, stageErr := s.stager.Run(ctx, result.Body, spec.Stages)
	if stageErr != nil {
		return nil, "", "", stageErr
	}

	item := sinks.Item{
		FinalURL:  result.FinalURL,
		ParentURL: parentURL,
		Status:    result.Status,
		Depth:     depth,
		Data:      data,
		Tier:      result.Tier,
		Step:      result.Step,
	}
	if len(spec.Source.Queries) > 0 {
		item.Query = target
	} else {
		item.URL = target
	}
	item.BlockReason, item.Attempts = attemptsOutput(result.Attempts)
	if len(spec.Stages) == 0 || spec.Sink.Body {
		item.Body = new(string(result.Body))
	}
	if err := s.sinker.Write(ctx, item); err != nil {
		return nil, "", "", err
	}

	return s.links.Extract(result.Body, result.FinalURL), "", "", nil
}

func attemptsOutput(attempts []tiers.Attempt) (blockReason string, out []sinks.Attempt) {
	if len(attempts) < 2 {
		return "", nil
	}
	for _, a := range attempts {
		if a.Kind == fault.Blocked || a.Kind == fault.RateLimit {
			blockReason = a.Reason
		}
	}
	return blockReason, toAttempts(attempts)
}

func stepsTried(attempts []tiers.Attempt) []string {
	var steps []string
	for _, a := range attempts {
		if a.Step != "" && !slices.Contains(steps, a.Step) {
			steps = append(steps, a.Step)
		}
	}
	return steps
}

func toAttempts(attempts []tiers.Attempt) []jobresult.Attempt {
	if len(attempts) == 0 {
		return nil
	}
	out := make([]jobresult.Attempt, 0, len(attempts))
	for _, a := range attempts {
		out = append(out, jobresult.Attempt{Tier: a.Tier, Step: a.Step, Status: a.Status, Reason: a.Reason, Ms: a.Duration.Milliseconds()})
	}
	return out
}
