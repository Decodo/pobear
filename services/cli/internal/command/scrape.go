package command

import (
	"context"
	"io"

	"github.com/spf13/cobra"

	"github.com/Decodo/pobear/pkg/exitcode"
	"github.com/Decodo/pobear/pkg/fault"
	"github.com/Decodo/pobear/pkg/jobresult"
	"github.com/Decodo/pobear/pkg/jobspec"
	"github.com/Decodo/pobear/services/cli/internal/jobgen"
	"github.com/Decodo/pobear/services/cli/internal/providerator"
	"github.com/Decodo/pobear/services/core"
)

type RunResult = jobresult.Result

type JobRunner interface {
	Run(ctx context.Context, data []byte, mode jobspec.Mode) (RunResult, fault.Kind, error)
}

type coreRunner struct{ svc *core.Service }

func NewJobRunner(svc *core.Service) JobRunner {
	return coreRunner{svc: svc}
}

func (r coreRunner) Run(ctx context.Context, data []byte, mode jobspec.Mode) (RunResult, fault.Kind, error) {
	return r.svc.Run(ctx, data, mode)
}

type Scrape struct {
	Runner          JobRunner
	Providers       *providerator.Providerator
	CredentialsPath string
}

func (s *Scrape) Run(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	var f commonFlags
	var queryFlags []string
	var queryFile string
	code := 0

	cmd := &cobra.Command{
		Use:   "scrape <url|file>",
		Short: (&Scrape{}).Summary(),
		Long: "Scrape a single URL, or every URL listed in a file.\n\n" +
			"The positional argument is either a single absolute http/https URL, or a\n" +
			"path to a file listing many: plain text, one URL per line, blank lines and\n" +
			"lines starting with # skipped.\n\n" +
			"For a provider template that takes a search term or product ID instead of a\n" +
			"URL, leave the argument out and pass --query (repeatable) or --query-file.",
		Args: func(cmd *cobra.Command, args []string) error {
			if len(queryFlags) == 0 && queryFile == "" {
				return requireExactlyOne("scrape requires a URL or file argument")(cmd, args)
			}
			if len(args) > 0 {
				return newCLIError(exitcode.UsageError, "scrape takes a URL or file argument, or --query/--query-file, not both")
			}
			return nil
		},
		RunE: func(_ *cobra.Command, cmdArgs []string) error {
			var urls, queries []string
			var cerr *cliError
			if len(cmdArgs) == 1 {
				urls, cerr = resolveScrapeURLs(cmdArgs[0])
			} else {
				queries, cerr = resolveQueries(queryFlags, queryFile)
			}
			if cerr != nil {
				return cerr
			}
			c, cerr := scrapeRun(ctx, s.Runner, s.Providers, s.CredentialsPath, urls, queries, &f, stdout, stderr)
			code = c
			if cerr != nil {
				return cerr
			}
			return nil
		},
	}
	registerCommonFlags(cmd, &f, 0)
	cmd.Flags().StringArrayVar(&queryFlags, "query", nil, "send this search term or product ID to a --provider template that takes a query, instead of a URL (repeatable)")
	cmd.Flags().StringVar(&queryFile, "query-file", "", "like --query, for every line of this file (blank lines and lines starting with # skipped)")
	wireProviderHelp(cmd, s.Providers, &f.provider)

	return runCobraCommand(cmd, args, stdin, stdout, stderr, &code)
}

func scrapeRun(ctx context.Context, runner JobRunner, providers *providerator.Providerator, credentialsPath string, urls, queries []string, f *commonFlags, stdout, stderr io.Writer) (int, *cliError) {
	source, noun, count := scrapeURLs, "URL", len(urls)
	if len(queries) > 0 {
		source, noun, count = scrapeQueries, "query", len(queries)
		if cerr := validateQueryFlags(f); cerr != nil {
			return 0, cerr
		}
	}

	stages, cerr := buildStages(f.extract, f.css)
	if cerr != nil {
		return 0, cerr
	}

	names := extractedFieldNames(f.extract, f.css)
	if cerr := validateBare(f.bare, names); cerr != nil {
		return 0, cerr
	}
	if cerr := validateBareSingleTarget(f.bare, isDirOut(f.out), count, noun); cerr != nil {
		return 0, cerr
	}

	fetchUse, cerr := resolveFetchUse(f)
	if cerr != nil {
		return 0, cerr
	}

	opts := mergeOptions(f.render, f.geo, f.opts)
	var fetchOptions map[string]any
	var warnings []string
	if f.provider != "" {
		var perr *cliError
		fetchOptions, warnings, perr = resolveProviderOptions(providers, credentialsPath, f.provider, f.template, source, opts, !f.printSpec && !f.printSpecVerbose)
		if perr != nil {
			return 0, perr
		}
	} else {
		fetchOptions = stringMapToAny(opts)
	}

	sinkUse, sinkPath := "stdout", ""
	if f.out != "" && !isDirOut(f.out) {
		sinkUse, sinkPath = "ndjson", f.out
	}

	profile, cerr := resolveProfile(f, fetchUse)
	if cerr != nil {
		return 0, cerr
	}
	if cerr := validateExpect(f); cerr != nil {
		return 0, cerr
	}

	headers, cerr := buildHeaders(f.headers)
	if cerr != nil {
		return 0, cerr
	}

	resolvedIn := jobgen.Input{
		URLs: urls, Queries: queries, FetchUse: fetchUse, Ladder: f.ladder, Proxy: f.proxy, Provider: f.provider, Template: f.template,
		Profile: profile, Options: fetchOptions, Timeout: f.timeout, Headers: headers, Expect: f.expect, Stages: stages,
		Concurrency: &f.concurrency, RPS: &f.rps, Retries: &f.retries, MaxProviderRequests: &f.maxProviderRequests,
		SinkUse: sinkUse, SinkPath: sinkPath, SinkBody: f.keepBody,
	}
	defaultsIn := jobgen.Input{URLs: urls, FetchUse: "local"}
	if len(queries) > 0 {
		defaultsIn = jobgen.Input{Queries: queries, FetchUse: "provider"}
	}

	rawField := ""
	if len(names) == 1 {
		rawField = names[0]
	}

	if !f.printSpec && !f.printSpecVerbose {
		printWarnings(stderr, warnings)
	}
	return printSpecOrRun(ctx, runner, resolvedIn, defaultsIn, f.printSpec, f.printSpecVerbose, f.bare, f.failOnEmpty, rawField, f.out, stdout, stderr)
}

func (*Scrape) Summary() string { return "Scrape a single URL, or every URL listed in a file" }
