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
	"github.com/Decodo/pobear/services/cli/internal/telemetry"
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
	result, kind, err := r.svc.Run(ctx, data, mode)
	telemetry.JobFinished(ctx, result, kind, err)
	return result, kind, err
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
			if err := f.ladder.checkArgs(args); err != nil {
				return err
			}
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
	registerCommonFlags(cmd, &f, DefaultScrapeParams())
	cmd.Flags().StringArrayVar(&queryFlags, "query", nil, "send this search term or product ID to a --provider template that takes a query, instead of a URL (repeatable)")
	cmd.Flags().StringVar(&queryFile, "query-file", "", "like --query, for every line of this file (blank lines and lines starting with # skipped)")
	wireProviderHelp(cmd, s.Providers, &f.provider)

	return runCobraCommand(cmd, args, stdin, stdout, stderr, &code)
}

func scrapeRun(ctx context.Context, runner JobRunner, providers *providerator.Providerator, credentialsPath string, urls, queries []string, f *commonFlags, stdout, stderr io.Writer) (int, *cliError) {
	params := f.jobParams()
	source, noun, count := scrapeURLs, "URL", len(urls)
	if len(queries) > 0 {
		source, noun, count = scrapeQueries, "query", len(queries)
		if cerr := validateQueryFlags(params); cerr != nil {
			return 0, cerr
		}
	}

	if _, cerr := parseCSS(f.css); cerr != nil {
		return 0, cerr
	}

	names := extractedFieldNames(f.extract, f.css)
	if cerr := validateBare(f.bare, names); cerr != nil {
		return 0, cerr
	}
	if cerr := validateBareSingleTarget(f.bare, isDirOut(f.out), count, noun); cerr != nil {
		return 0, cerr
	}

	resolvedIn, warnings, cerr := buildJobInput(params, providers, credentialsPath, source, !f.printSpec && !f.printSpecVerbose)
	if cerr != nil {
		return 0, cerr
	}
	resolvedIn.URLs, resolvedIn.Queries = urls, queries
	resolvedIn.SinkUse, resolvedIn.SinkPath = sinkTarget(f.out)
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
