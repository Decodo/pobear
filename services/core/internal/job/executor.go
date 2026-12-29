package job

import (
	"context"
	"errors"
	"strconv"
	"sync"

	"github.com/Decodo/pobear/pkg/fault"
	"github.com/Decodo/pobear/pkg/jobresult"
	"github.com/Decodo/pobear/pkg/jobspec"
	"github.com/Decodo/pobear/services/core/internal/job/pool"
	"github.com/Decodo/pobear/services/core/internal/job/workers"
)

type ScrapeWorker interface {
	Run(ctx context.Context, spec *jobspec.Spec, target, parentURL string, depth int, gate workers.EmitGate) (links []string, blockedReason string, kind fault.Kind, err error)
}

type CrawlWorker interface {
	Run(ctx context.Context, spec *jobspec.Spec) (Result, error)
}

type SinkCloser interface {
	Close() error
}

type Result = jobresult.Result

type Executor struct {
	scrape ScrapeWorker
	crawl  CrawlWorker
	sink   SinkCloser
}

func NewExecutor(scrape ScrapeWorker, crawl CrawlWorker, sink SinkCloser) *Executor {
	return &Executor{scrape: scrape, crawl: crawl, sink: sink}
}

func (e *Executor) Run(ctx context.Context, spec *jobspec.Spec) (result Result, err error) {
	defer func() {
		if closeErr := e.sink.Close(); closeErr != nil && err == nil {
			err = closeErr
		}
		if err == nil && ctx.Err() != nil {
			err = context.Cause(ctx)
		}
	}()

	if spec.Source.Crawl != nil {
		result, err = e.crawl.Run(ctx, spec)
		return
	}

	p := pool.New(spec.Limits.Concurrency)
	var mu sync.Mutex

	targets, isQuery := spec.Source.URLs, false
	if len(spec.Source.Queries) > 0 {
		targets, isQuery = spec.Source.Queries, true
	}

	for _, target := range targets {
		p.Submit(func() {
			if ctx.Err() != nil {
				return
			}
			_, _, kind, scrapeErr := e.scrape.Run(ctx, spec, target, "", 0, nil)
			if (scrapeErr != nil || kind != "") && ctx.Err() != nil {
				return
			}

			item := jobresult.Item{URL: target}
			subject := target
			if isQuery {
				item = jobresult.Item{Query: target}
				subject = strconv.Quote(target)
			}

			mu.Lock()
			defer mu.Unlock()
			if scrapeErr == nil && kind == "" {
				result.Succeeded++
				item.Outcome = jobresult.Succeeded
				result.Items = append(result.Items, item)
				return
			}
			result.Failed++
			errMsg := ""
			if kind != "" {
				result.Kinds = append(result.Kinds, kind)
			}
			if scrapeErr != nil {
				errMsg = scrapeErr.Error()
				result.Errors = append(result.Errors, fault.FormatFailure(subject, kind, scrapeErr))
			}
			item.Outcome, item.Kind, item.Err = jobresult.Failed, kind, errMsg
			if fe, ok := errors.AsType[*workers.FetchError](scrapeErr); ok {
				item.Tier, item.Step, item.Status, item.Reason, item.Attempts = fe.Tier, fe.Step, fe.Status, fe.Reason, fe.Attempts
			}
			result.Items = append(result.Items, item)
		})
	}
	p.Wait()

	return
}
