package command

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/Decodo/pobear/pkg/exitcode"
	"github.com/Decodo/pobear/pkg/jobspec"
	"github.com/Decodo/pobear/pkg/utils"
	"github.com/Decodo/pobear/services/cli/internal/jobgen"
)

func mergeOptions(render bool, geo string, opts []string) map[string]string {
	m := map[string]string{}
	if render {
		m["render"] = "true"
	}
	if geo != "" {
		m["geo"] = geo
	}
	for _, kv := range opts {
		name, val, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}
		m[name] = val
	}
	if len(m) == 0 {
		return nil
	}
	return m
}

func stringMapToAny(m map[string]string) map[string]any {
	if len(m) == 0 {
		return nil
	}
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

var extractValues = []string{"raw", "markdown", "markdown-only-main"}

func buildStages(p JobParams) ([]jobspec.Stage, *cliError) {
	var stages []jobspec.Stage
	if p.Extract != "" {
		if !slices.Contains(extractValues, p.Extract) {
			return nil, newCLIError(exitcode.UsageError, "--extract must be one of %s, got %q", strings.Join(extractValues, ", "), p.Extract)
		}
		stages = append(stages, jobspec.Stage{Use: p.Extract, IncludeTags: p.IncludeTags, ExcludeTags: p.ExcludeTags})
	}
	if cerr := requireMarkdownForTags(p); cerr != nil {
		return nil, cerr
	}
	if len(p.CSS) > 0 {
		fields, cerr := parseCSS(p.CSS)
		if cerr != nil {
			return nil, cerr
		}
		if _, ok := fields[p.Extract]; ok {
			return nil, newCLIError(exitcode.UsageError, "--css field %q clashes with --extract %s; rename the field", p.Extract, p.Extract)
		}
		stages = append(stages, jobspec.Stage{Use: "css", Fields: fields})
	}
	return stages, nil
}

func requireMarkdownForTags(p JobParams) *cliError {
	if p.Extract == "markdown" || p.Extract == "markdown-only-main" {
		return nil
	}
	var flag string
	switch {
	case len(p.IncludeTags) > 0:
		flag = "--include-tags"
	case len(p.ExcludeTags) > 0:
		flag = "--exclude-tags"
	default:
		return nil
	}
	return newCLIError(exitcode.UsageError, "%s needs --extract markdown or markdown-only-main", flag)
}

func parseCSS(css []string) (map[string]string, *cliError) {
	fields := make(map[string]string, len(css))
	for _, kv := range css {
		name, sel, ok := strings.Cut(kv, "=")
		if !ok {
			return nil, newCLIError(exitcode.UsageError, "invalid --css %q, want name=selector", kv)
		}
		if name == "" {
			return nil, newCLIError(exitcode.UsageError, "invalid --css %q, field name is empty", kv)
		}
		if _, dup := fields[name]; dup {
			return nil, newCLIError(exitcode.UsageError, "--css field %q is set more than once", name)
		}
		fields[name] = sel
	}
	return fields, nil
}

func buildHeaders(headers []string) (map[string]string, *cliError) {
	if len(headers) == 0 {
		return nil, nil
	}
	fields := make(map[string]string, len(headers))
	seen := make(map[string]string, len(headers))
	for _, kv := range headers {
		name, val, ok := strings.Cut(kv, ":")
		if !ok {
			return nil, newCLIError(exitcode.UsageError, "invalid --header %q, want \"name: value\"", kv)
		}
		name = strings.TrimSpace(name)
		if name == "" {
			return nil, newCLIError(exitcode.UsageError, "invalid --header %q, header name is empty", kv)
		}
		canonical := http.CanonicalHeaderKey(name)
		if first, dup := seen[canonical]; dup {
			if first == name {
				return nil, newCLIError(exitcode.UsageError, "--header %q is set more than once", name)
			}
			return nil, newCLIError(exitcode.UsageError, "--header %q duplicates %q; header names are case-insensitive", name, first)
		}
		seen[canonical] = name
		fields[name] = strings.TrimLeft(val, " ")
	}
	return fields, nil
}

func extractedFieldNames(extract string, css []string) []string {
	var names []string
	if extract != "" {
		names = append(names, extract)
	}
	for _, kv := range css {
		name, _, _ := strings.Cut(kv, "=")
		names = append(names, name)
	}
	return names
}

func validateBare(bare bool, names []string) *cliError {
	if !bare || len(names) <= 1 {
		return nil
	}
	return newCLIError(exitcode.UsageError, "--bare requires at most one extracted value, but %d fields are set (%s)", len(names), strings.Join(names, ", "))
}

func validateBareSingleTarget(bare, dirOut bool, count int, noun string) *cliError {
	if !bare || dirOut || count <= 1 {
		return nil
	}
	return newCLIError(exitcode.UsageError, "--bare requires exactly one %s to be targeted, got %d", noun, count)
}

func validateBareCrawlDepth(bare, dirOut bool, depth int) *cliError {
	if !bare || dirOut || depth == 0 {
		return nil
	}
	return newCLIError(exitcode.UsageError, "--bare requires --depth 0 -- crawling deeper can discover more than one page, and --bare only ever prints a single value (use --out <dir> to write one file per page instead)")
}

func fileLines(data []byte) []string {
	var lines []string
	for line := range strings.SplitSeq(strings.TrimPrefix(string(data), "\ufeff"), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		lines = append(lines, line)
	}
	return lines
}

func resolveScrapeURLs(arg string) ([]string, *cliError) {
	if utils.IsAbsoluteHTTPURL(arg) {
		return []string{arg}, nil
	}
	data, err := os.ReadFile(arg) //nolint:gosec // arg is the CLI's own positional argument, this command's documented file-path contract
	if err != nil {
		return nil, newCLIError(exitcode.UsageError, "%v", err)
	}
	var urls []string
	for _, line := range fileLines(data) {
		if !utils.IsAbsoluteHTTPURL(line) {
			return nil, newCLIError(exitcode.UsageError, "%s: not an absolute http/https URL: %q", arg, line)
		}
		urls = append(urls, line)
	}
	if len(urls) == 0 {
		return nil, newCLIError(exitcode.UsageError, "%s: no URLs found", arg)
	}
	return urls, nil
}

func resolveQueries(flagValues []string, file string) ([]string, *cliError) {
	queries := make([]string, 0, len(flagValues))
	for _, q := range flagValues {
		if strings.TrimSpace(q) == "" {
			return nil, newCLIError(exitcode.UsageError, "--query needs a non-empty value")
		}
		queries = append(queries, q)
	}
	if file == "" {
		return queries, nil
	}

	data, err := os.ReadFile(file) //nolint:gosec // file is the CLI's own --query-file flag, this command's documented file-path contract
	if err != nil {
		return nil, newCLIError(exitcode.UsageError, "%v", err)
	}
	lines := fileLines(data)
	if len(lines) == 0 {
		return nil, newCLIError(exitcode.UsageError, "%s: no queries found", file)
	}
	return append(queries, lines...), nil
}

func validateQueryFlags(p JobParams) *cliError {
	if len(p.Steps) > 0 {
		return newCLIError(exitcode.UsageError, "--query can't be combined with steps in --ladder: a provider step uses the provider's default template")
	}
	if p.Provider == "" {
		return newCLIError(exitcode.UsageError, "--query needs --provider: queries go straight to a provider template")
	}
	if p.Proxy != "" || p.Ladder || p.Browser != "" {
		return newCLIError(exitcode.UsageError, "--query can't be combined with --proxy, --ladder or --browser: queries only go to the provider")
	}
	return nil
}

func buildErrorToCLIError(err error) *cliError {
	if verr, ok := errors.AsType[*jobspec.ValidationError](err); ok {
		return newCLIError(exitcode.UsageError, "spec: %s", verr.Message)
	}
	return newCLIError(exitcode.Fatal, "%v", err)
}

var specFlags = map[string]string{
	"fetch.timeout":              "--timeout",
	"fetch.expect":               "--expect",
	"fetch.browser":              "--browser",
	"fetch.noRedirects":          "--no-redirects",
	"fetch.profile":              "--profile",
	"fetch.proxy":                "--proxy",
	"limits.concurrency":         "--concurrency",
	"limits.rps":                 "--rps",
	"limits.retries":             "--retries",
	"limits.maxProviderRequests": "--max-provider-requests",
	"source.crawl.depth":         "--depth",
	"source.crawl.maxPages":      "--max-pages",
	"source.crawl.maxDuration":   "--max-duration",
	"source.crawl.scope":         "--scope",
	"source.crawl.include":       "--include",
	"source.crawl.exclude":       "--exclude",
}

var ladderStepPath = regexp.MustCompile(`^fetch\.ladder\[\d+\]$`)

var specFieldFlags = strings.NewReplacer(
	"`fetch.ladder`", "--ladder",
	"`fetch.proxy`", "--proxy",
	"`fetch.browser`", "--browser",
	"`source.queries`", "--query",
)

var cssFieldPath = regexp.MustCompile(`^stages\[\d+\]\.fields\.(.+)$`)

var tagFilterPath = regexp.MustCompile(`^stages\[\d+\]\.(include|exclude)Tags$`)

var backtickPair = regexp.MustCompile("`([^`]*)`")

func flagErrorToCLIError(err error) *cliError {
	verr, ok := errors.AsType[*jobspec.ValidationError](err)
	if !ok {
		return buildErrorToCLIError(err)
	}
	flag, ok := specFlags[verr.Field]
	if m := cssFieldPath.FindStringSubmatch(verr.Field); m != nil {
		flag, ok = fmt.Sprintf("--css field %q", m[1]), true
	}
	if m := tagFilterPath.FindStringSubmatch(verr.Field); m != nil {
		flag, ok = "--"+m[1]+"-tags", true
	}
	if ladderStepPath.MatchString(verr.Field) {
		flag, ok = "--ladder", true
	}
	if !ok {
		return buildErrorToCLIError(err)
	}
	rest, ok := strings.CutPrefix(verr.Message, "`"+verr.Field+"`")
	if !ok {
		rest, ok = strings.CutPrefix(verr.Message, "`"+verr.Field+": true`")
	}
	if !ok {
		return buildErrorToCLIError(err)
	}
	return newCLIError(exitcode.UsageError, "%s%s", flag, MapUnquoted(rest, func(s string) string { return removeBackticks(specFieldFlags.Replace(s)) }))
}

func removeBackticks(s string) string {
	return backtickPair.ReplaceAllString(s, "$1")
}

func printSpecOrRun(ctx context.Context, runner JobRunner, resolvedIn, defaultsIn jobgen.Input, printSpec, printSpecVerbose, bare, failOnEmpty bool, rawField, outPath string, stdout, stderr io.Writer) (int, *cliError) {
	resolved, err := jobgen.Build(resolvedIn)
	if err != nil {
		return 0, flagErrorToCLIError(err)
	}

	if printSpecVerbose {
		return printJSON(resolved, stdout)
	}
	if printSpec {
		defaults, err := jobgen.Build(defaultsIn)
		if err != nil {
			return 0, flagErrorToCLIError(err)
		}
		data, err := jobgen.MinimalJSON(resolved, defaults)
		if err != nil {
			return 0, newCLIError(exitcode.Fatal, "%v", err)
		}
		fmt.Fprintln(stdout, string(data))
		return exitcode.Success, nil
	}

	if isDirOut(outPath) {
		return runJobToDir(ctx, runner, resolved, bare, failOnEmpty, rawField, outPath, stderr)
	}
	if bare {
		return runJobRaw(ctx, runner, resolved, failOnEmpty, rawField, outPath, stdout, stderr)
	}
	return runJob(ctx, runner, resolved, failOnEmpty, stderr)
}

type verboseFetch struct {
	Use         string                              `json:"use,omitempty"`
	Ladder      jobspec.Ladder                      `json:"ladder"`
	Name        string                              `json:"name,omitempty"`
	Template    string                              `json:"template,omitempty"`
	Proxy       string                              `json:"proxy,omitempty"`
	Browser     string                              `json:"browser,omitempty"`
	Profile     string                              `json:"profile,omitempty"`
	Options     map[string]any                      `json:"options,omitempty"`
	Providers   map[string]jobspec.ProviderSettings `json:"providers,omitempty"`
	Timeout     string                              `json:"timeout,omitempty"`
	NoRedirects bool                                `json:"noRedirects"`
	Headers     map[string]string                   `json:"headers,omitempty"`
	Expect      string                              `json:"expect,omitempty"`
}

type verboseSink struct {
	Use  string `json:"use"`
	Path string `json:"path,omitempty"`
	Body bool   `json:"body"`
}

type verboseSpec struct {
	Version int             `json:"version"`
	Source  jobspec.Source  `json:"source"`
	Fetch   verboseFetch    `json:"fetch"`
	Limits  jobspec.Limits  `json:"limits"`
	Stages  []jobspec.Stage `json:"stages"`
	Sink    verboseSink     `json:"sink"`
}

func printJSON(spec *jobspec.Spec, stdout io.Writer) (int, *cliError) {
	v := verboseSpec{
		Version: spec.Version,
		Source:  spec.Source,
		Fetch: verboseFetch{
			Use: spec.Fetch.Use, Ladder: spec.Fetch.Ladder, Name: spec.Fetch.Name, Template: spec.Fetch.Template,
			Proxy: spec.Fetch.Proxy, Browser: spec.Fetch.Browser, Profile: spec.Fetch.Profile, Options: spec.Fetch.Options, Providers: spec.Fetch.Providers,
			Timeout: spec.Fetch.Timeout, NoRedirects: spec.Fetch.NoRedirects, Headers: spec.Fetch.Headers, Expect: spec.Fetch.Expect,
		},
		Limits: spec.Limits,
		Stages: spec.Stages,
		Sink:   verboseSink{Use: spec.Sink.Use, Path: spec.Sink.Path, Body: spec.Sink.Body},
	}
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return 0, newCLIError(exitcode.Fatal, "%v", err)
	}
	fmt.Fprintln(stdout, string(data))
	return exitcode.Success, nil
}

func runJob(ctx context.Context, runner JobRunner, spec *jobspec.Spec, failOnEmpty bool, stderr io.Writer) (int, *cliError) {
	data, err := yaml.Marshal(spec)
	if err != nil {
		return 0, newCLIError(exitcode.Fatal, "%v", err)
	}
	code, result, cerr := execAndSummarize(ctx, runner, data, stderr, flagErrorToCLIError)
	if cerr != nil {
		return code, cerr
	}
	if cerr := failIfAllEmpty(failOnEmpty, code, result); cerr != nil {
		return 0, cerr
	}
	return code, nil
}

func failIfAllEmpty(failOnEmpty bool, code int, result RunResult) *cliError {
	if failOnEmpty && !exitcode.Interrupted(code) && result.Succeeded > 0 && result.Empty == result.Succeeded {
		return newCLIError(exitcode.Fatal, "every fetched item extracted nothing (%d items)", result.Empty)
	}
	return nil
}

func execAndSummarize(ctx context.Context, runner JobRunner, data []byte, stderr io.Writer, wordError func(error) *cliError) (int, RunResult, *cliError) {
	ctx, release := WithInterrupt(ctx, func() {
		fmt.Fprintln(stderr, StoppingMessage)
	})
	defer release()
	result, kind, err := runner.Run(ctx, data, jobspec.ModePlain)
	stopCode, stopped := InterruptCode(ctx)
	if err != nil && !stopped {
		if _, ok := errors.AsType[*jobspec.ValidationError](err); ok {
			return 0, RunResult{}, wordError(err)
		}
		if kind != "" {
			return 0, RunResult{}, newCLIError(exitcode.FromValidationFault(kind), "%v", err)
		}
		return 0, RunResult{}, newCLIError(exitcode.Fatal, "%v", err)
	}
	for _, e := range result.Errors {
		fmt.Fprintln(stderr, e)
	}
	summary := fmt.Sprintf("fetched %d, errors %d, skipped %d", result.Succeeded, result.Failed, result.Skipped)
	if result.Empty > 0 {
		summary += fmt.Sprintf(", empty %d", result.Empty)
	}
	fmt.Fprintln(stderr, summary)
	if stopped {
		return stopCode, result, nil
	}
	return exitcode.FromRun(result.Succeeded, result.Failed, result.Kinds), result, nil
}
