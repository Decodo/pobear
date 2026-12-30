package command

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"

	"github.com/Decodo/pobear/pkg/jobresult"
	"github.com/Decodo/pobear/pkg/jobspec"
	"github.com/Decodo/pobear/services/cli/internal/jobgen"
	"github.com/Decodo/pobear/services/cli/internal/providerator"
)

type Jobs struct {
	Runner          JobRunner
	Providers       *providerator.Providerator
	CredentialsPath string
}

type Record struct {
	URL         string              `json:"url"`
	Query       string              `json:"query"`
	FinalURL    string              `json:"finalUrl"`
	ParentURL   string              `json:"parentUrl"`
	Status      int                 `json:"status"`
	Depth       int                 `json:"depth"`
	Body        string              `json:"body"`
	Data        map[string]any      `json:"data"`
	Tier        string              `json:"tier"`
	Step        string              `json:"step"`
	BlockReason string              `json:"blockReason"`
	Attempts    []jobresult.Attempt `json:"attempts"`
}

func DefaultScrapeParams() JobParams {
	return JobParams{Profile: "chrome", Timeout: "30s", Concurrency: 8, Retries: 3, RPS: 0}
}

func DefaultCrawlParams() JobParams {
	p := DefaultScrapeParams()
	p.RPS = 16
	return p
}

func (j *Jobs) ScrapeSpec(p JobParams, urls, queries []string) (*jobspec.Spec, []string, error) {
	source := scrapeURLs
	if len(queries) > 0 {
		source = scrapeQueries
		if cerr := validateQueryFlags(p); cerr != nil {
			return nil, nil, cerr
		}
	}
	in, warnings, cerr := buildJobInput(p, j.Providers, j.CredentialsPath, source, true)
	if cerr != nil {
		return nil, nil, cerr
	}
	in.URLs, in.Queries = urls, queries
	return buildSpec(in, warnings)
}

func (j *Jobs) CrawlSpec(p JobParams, seed string, crawl jobgen.CrawlInput, noRedirects bool) (*jobspec.Spec, []string, error) {
	in, warnings, cerr := buildJobInput(p, j.Providers, j.CredentialsPath, crawlSeeds, true)
	if cerr != nil {
		return nil, nil, cerr
	}
	in.URLs, in.Crawl, in.NoRedirects = []string{seed}, &crawl, noRedirects
	return buildSpec(in, warnings)
}

func buildSpec(in jobgen.Input, warnings []string) (*jobspec.Spec, []string, error) {
	spec, err := jobgen.Build(in)
	if err != nil {
		return nil, nil, flagErrorToCLIError(err)
	}
	return spec, warnings, nil
}

func (j *Jobs) Collect(ctx context.Context, spec *jobspec.Spec) ([]Record, jobresult.Result, error) {
	tmpDir, err := os.MkdirTemp("", "pobear-collect-*")
	if err != nil {
		return nil, jobresult.Result{}, err
	}
	defer os.RemoveAll(tmpDir)
	tmpPath := filepath.Join(tmpDir, "out.ndjson")

	collect := *spec
	collect.Sink.Use, collect.Sink.Path = "ndjson", tmpPath

	data, err := yaml.Marshal(&collect)
	if err != nil {
		return nil, jobresult.Result{}, err
	}

	result, kind, err := j.Runner.Run(ctx, data, jobspec.ModePlain)
	if err != nil {
		if _, ok := errors.AsType[*jobspec.ValidationError](err); ok {
			return nil, jobresult.Result{}, flagErrorToCLIError(err)
		}
		if kind != "" {
			return nil, jobresult.Result{}, fmt.Errorf("%s: %w", kind, err)
		}
		return nil, jobresult.Result{}, err
	}

	records, err := readRecords(tmpPath)
	if err != nil {
		return nil, jobresult.Result{}, err
	}
	return records, result, nil
}

func readRecords(path string) ([]Record, error) {
	f, err := os.Open(path) //nolint:gosec // path is Collect's own os.MkdirTemp file, not user-controlled input
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var records []Record
	dec := json.NewDecoder(f)
	for {
		var r Record
		err := dec.Decode(&r)
		if errors.Is(err, io.EOF) {
			return records, nil
		}
		if err != nil {
			return nil, fmt.Errorf("reading job output: %w", err)
		}
		records = append(records, r)
	}
}
