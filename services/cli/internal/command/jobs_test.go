package command_test

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/Decodo/pobear/pkg/fault"
	"github.com/Decodo/pobear/pkg/jobresult"
	"github.com/Decodo/pobear/pkg/jobspec"
	"github.com/Decodo/pobear/services/cli/internal/command"
	"github.com/Decodo/pobear/services/cli/internal/jobgen"
	"github.com/Decodo/pobear/services/cli/internal/providerator"
)

type sinkWritingRunner struct {
	lines   []string
	result  jobresult.Result
	kind    fault.Kind
	err     error
	gotSink jobspec.Sink
}

func (r *sinkWritingRunner) Run(_ context.Context, data []byte, _ jobspec.Mode) (jobresult.Result, fault.Kind, error) {
	var spec jobspec.Spec
	if err := yaml.Unmarshal(data, &spec); err != nil {
		return jobresult.Result{}, "", err
	}
	r.gotSink = spec.Sink
	if r.err != nil {
		return jobresult.Result{}, r.kind, r.err
	}
	if len(r.lines) > 0 {
		out := strings.Join(r.lines, "\n") + "\n"
		if err := os.WriteFile(spec.Sink.Path, []byte(out), 0o600); err != nil {
			return jobresult.Result{}, "", err
		}
	}
	return r.result, "", nil
}

func TestCollectForcesNDJSONAndReadsEveryRecord(t *testing.T) {
	failed := jobresult.Item{URL: "https://b.test", Outcome: jobresult.Failed, Kind: fault.Blocked, Tier: "proxy", Status: 403, Reason: "cf-challenge"}
	runner := &sinkWritingRunner{
		lines: []string{
			`{"url":"https://a.test","status":200,"tier":"local","data":{"markdown":"# A"}}`,
			`{"url":"https://c.test","status":200,"tier":"proxy","blockReason":"status-403","attempts":[{"tier":"local","status":403,"reason":"status-403","ms":12},{"tier":"proxy","status":200,"ms":30}]}`,
		},
		result: jobresult.Result{Succeeded: 2, Failed: 1, Items: []jobresult.Item{failed}},
	}
	jobs := &command.Jobs{Runner: runner}
	spec := &jobspec.Spec{Version: 1, Sink: jobspec.Sink{Use: "stdout"}}

	records, result, err := jobs.Collect(context.Background(), spec)
	if err != nil {
		t.Fatalf("Collect: %v", err)
	}

	if runner.gotSink.Use != "ndjson" || runner.gotSink.Path == "" {
		t.Errorf("runner got sink %+v, want ndjson with a temp path", runner.gotSink)
	}
	if spec.Sink.Use != "stdout" {
		t.Errorf("caller's spec sink = %+v, want it left unchanged", spec.Sink)
	}
	if _, err := os.Stat(filepath.Dir(runner.gotSink.Path)); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("temp dir still there after Collect (stat err = %v)", err)
	}

	if len(records) != 2 {
		t.Fatalf("records = %+v, want 2", records)
	}
	if records[0].URL != "https://a.test" || records[0].Tier != "local" || records[0].Data["markdown"] != "# A" {
		t.Errorf("records[0] = %+v, want a.test from local with markdown", records[0])
	}
	wantAttempts := []jobresult.Attempt{{Tier: "local", Status: 403, Reason: "status-403", Ms: 12}, {Tier: "proxy", Status: 200, Ms: 30}}
	if records[1].BlockReason != "status-403" || !slices.Equal(records[1].Attempts, wantAttempts) {
		t.Errorf("records[1] = %+v, want blockReason status-403 and attempts %+v", records[1], wantAttempts)
	}

	if result.Failed != 1 || len(result.Items) != 1 || result.Items[0].Tier != "proxy" || result.Items[0].Reason != "cf-challenge" {
		t.Errorf("result = %+v, want the runner's result with the failed item's tier and reason", result)
	}
}

func TestCollectWithNoOutputHasNoRecords(t *testing.T) {
	runner := &sinkWritingRunner{result: jobresult.Result{Failed: 1}}
	jobs := &command.Jobs{Runner: runner}

	records, result, err := jobs.Collect(context.Background(), &jobspec.Spec{Version: 1})
	if err != nil {
		t.Fatalf("Collect: %v", err)
	}
	if len(records) != 0 || result.Failed != 1 {
		t.Errorf("records = %+v, result = %+v, want no records and Failed=1", records, result)
	}
}

func TestCollectReturnsRunnerErrors(t *testing.T) {
	tests := []struct {
		name    string
		kind    fault.Kind
		err     error
		wantMsg string
	}{
		{"spec validation", fault.Spec, &jobspec.ValidationError{Field: "fetch.use", Message: "unknown tier"}, "spec: unknown tier"},
		{"with a fault kind", fault.Auth, errors.New("no credential for acme"), "auth: no credential for acme"},
		{"plain error", "", errors.New("disk full"), "disk full"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			jobs := &command.Jobs{Runner: &sinkWritingRunner{kind: tt.kind, err: tt.err}}
			_, _, err := jobs.Collect(context.Background(), &jobspec.Spec{Version: 1})
			if err == nil || err.Error() != tt.wantMsg {
				t.Errorf("err = %v, want %q", err, tt.wantMsg)
			}
		})
	}
}

func TestScrapeSpec(t *testing.T) {
	jobs := &command.Jobs{Providers: providerator.New(t.TempDir())}
	p := command.DefaultScrapeParams()
	p.Extract = "markdown"

	spec, warnings, err := jobs.ScrapeSpec(p, []string{"https://a.test"}, nil)
	if err != nil {
		t.Fatalf("ScrapeSpec: %v", err)
	}
	if len(warnings) != 0 {
		t.Errorf("warnings = %v, want none", warnings)
	}
	if !slices.Equal(spec.Source.URLs, []string{"https://a.test"}) {
		t.Errorf("Source.URLs = %v, want [https://a.test]", spec.Source.URLs)
	}
	if spec.Fetch.Use != "local" || spec.Fetch.Profile != "chrome" || spec.Fetch.Timeout != "30s" {
		t.Errorf("Fetch = %+v, want local, chrome, 30s", spec.Fetch)
	}
	if spec.Limits.Concurrency != 8 || spec.Limits.Retries != 3 || spec.Limits.RPS != 0 {
		t.Errorf("Limits = %+v, want the scrape flag defaults", spec.Limits)
	}
	if len(spec.Stages) != 1 || spec.Stages[0].Use != "markdown" {
		t.Errorf("Stages = %+v, want one markdown stage", spec.Stages)
	}
}

func TestScrapeSpecErrors(t *testing.T) {
	jobs := &command.Jobs{Providers: providerator.New(t.TempDir())}
	badTimeout := command.DefaultScrapeParams()
	badTimeout.Timeout = "soon"

	tests := []struct {
		name    string
		params  command.JobParams
		urls    []string
		queries []string
		wantMsg string
	}{
		{"query without a provider", command.DefaultScrapeParams(), nil, []string{"iphone"}, "--query needs --provider"},
		{"spec rule from jobgen.Build", badTimeout, []string{"https://a.test"}, nil, "--timeout is not a valid duration: \"soon\""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, _, err := jobs.ScrapeSpec(tt.params, tt.urls, tt.queries)
			if err == nil || !strings.Contains(err.Error(), tt.wantMsg) {
				t.Errorf("err = %v, want it to contain %q", err, tt.wantMsg)
			}
		})
	}
}

func TestCrawlSpec(t *testing.T) {
	jobs := &command.Jobs{Providers: providerator.New(t.TempDir())}
	maxPages := 10
	crawl := jobgen.CrawlInput{Depth: 2, MaxPages: &maxPages, Scope: "same-host", Robots: "respect"}

	spec, _, err := jobs.CrawlSpec(command.DefaultCrawlParams(), "https://a.test", crawl, true)
	if err != nil {
		t.Fatalf("CrawlSpec: %v", err)
	}
	c := spec.Source.Crawl
	if c == nil || !slices.Equal(c.Seeds, []string{"https://a.test"}) || c.Depth != 2 || c.MaxPages != 10 {
		t.Fatalf("Source.Crawl = %+v, want seed a.test, depth 2, maxPages 10", c)
	}
	if !spec.Fetch.NoRedirects || spec.Limits.RPS != 16 {
		t.Errorf("NoRedirects = %v, RPS = %d, want true and the crawl default 16", spec.Fetch.NoRedirects, spec.Limits.RPS)
	}
}
