package command_test

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Decodo/pobear/pkg/fault"
	"github.com/Decodo/pobear/pkg/jobspec"
	"github.com/Decodo/pobear/services/cli/internal/command"
	"github.com/Decodo/pobear/services/cli/internal/providerator"
)

type fakeRunner struct {
	gotData []byte
	gotMode jobspec.Mode
	result  command.RunResult
	kind    fault.Kind
	err     error
}

func (f *fakeRunner) Run(_ context.Context, data []byte, mode jobspec.Mode) (command.RunResult, fault.Kind, error) {
	f.gotData = data
	f.gotMode = mode
	return f.result, f.kind, f.err
}

func TestScrapePrintSpecDoesNotRunTheJob(t *testing.T) {
	args := cliArgs("scrape https://example.com --print-spec")

	runner := &fakeRunner{}
	cmd := &command.Scrape{Runner: runner, Providers: providerator.New(t.TempDir())}

	var stdout, stderr bytes.Buffer
	got := cmd.Run(context.Background(), args, bytes.NewReader(nil), &stdout, &stderr)

	if got != 0 {
		t.Fatalf("Run() = %d, want 0", got)
	}
	if runner.gotData != nil {
		t.Fatalf("runner was called (gotData = %q), want it never called for --print-spec", runner.gotData)
	}
}

func TestScrapeOutDirPassesBodySettingToRunner(t *testing.T) {
	tests := []struct {
		name     string
		flags    string
		wantBody bool
	}{
		{name: "default", flags: "--extract markdown", wantBody: false},
		{name: "keep-body", flags: "--extract markdown --keep-body", wantBody: true},
		{name: "bare keep-body", flags: "--extract markdown --keep-body --bare", wantBody: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			outDir := t.TempDir() + "/"
			args := append(cliArgs("scrape https://example.com "+tt.flags), "--out", outDir)

			runner := &fakeRunner{}
			cmd := &command.Scrape{Runner: runner, Providers: providerator.New(t.TempDir())}
			cmd.Run(t.Context(), args, bytes.NewReader(nil), &bytes.Buffer{}, &bytes.Buffer{})

			if runner.gotData == nil {
				t.Fatal("runner was never called")
			}
			spec, err := jobspec.Parse(runner.gotData, jobspec.ModePlain)
			if err != nil {
				t.Fatalf("parsing the spec the runner got: %v\n%s", err, runner.gotData)
			}
			if spec.Sink.Use != "ndjson" || spec.Sink.Path == "" || strings.HasPrefix(spec.Sink.Path, outDir) {
				t.Errorf("sink = %+v, want ndjson to a temp file outside %s", spec.Sink, outDir)
			}
			if spec.Sink.Body != tt.wantBody {
				t.Errorf("sink.body = %v, want %v", spec.Sink.Body, tt.wantBody)
			}
		})
	}
}

func TestExpectReachesTheRunner(t *testing.T) {
	tests := []struct {
		name       string
		invocation string
		outDir     bool
	}{
		{name: "scrape", invocation: "scrape https://example.com --expect .price"},
		{name: "scrape bare", invocation: "scrape https://example.com --expect .price --bare"},
		{name: "scrape out dir", invocation: "scrape https://example.com --expect .price", outDir: true},
		{name: "crawl", invocation: "crawl https://example.com --expect .price"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			args := cliArgs(tt.invocation)
			if tt.outDir {
				args = append(args, "--out", t.TempDir()+"/")
			}

			runner := &fakeRunner{}
			providers := providerator.New(t.TempDir())
			if strings.HasPrefix(tt.invocation, "crawl") {
				(&command.Crawl{Runner: runner, Providers: providers}).Run(t.Context(), args, bytes.NewReader(nil), &bytes.Buffer{}, &bytes.Buffer{})
			} else {
				(&command.Scrape{Runner: runner, Providers: providers}).Run(t.Context(), args, bytes.NewReader(nil), &bytes.Buffer{}, &bytes.Buffer{})
			}

			if runner.gotData == nil {
				t.Fatal("runner was never called")
			}
			spec, err := jobspec.Parse(runner.gotData, jobspec.ModePlain)
			if err != nil {
				t.Fatalf("parsing the spec the runner got: %v\n%s", err, runner.gotData)
			}
			if spec.Fetch.Expect != ".price" {
				t.Errorf("fetch.expect = %q, want %q\n%s", spec.Fetch.Expect, ".price", runner.gotData)
			}
		})
	}
}

func TestEmptyExpectIsAUsageError(t *testing.T) {
	for _, invocation := range []string{"scrape https://example.com --expect=", "crawl https://example.com --expect="} {
		t.Run(invocation, func(t *testing.T) {
			runner := &fakeRunner{}
			providers := providerator.New(t.TempDir())
			var stderr bytes.Buffer
			var got int
			if strings.HasPrefix(invocation, "crawl") {
				got = (&command.Crawl{Runner: runner, Providers: providers}).Run(t.Context(), cliArgs(invocation), bytes.NewReader(nil), &bytes.Buffer{}, &stderr)
			} else {
				got = (&command.Scrape{Runner: runner, Providers: providers}).Run(t.Context(), cliArgs(invocation), bytes.NewReader(nil), &bytes.Buffer{}, &stderr)
			}

			if got != 3 {
				t.Fatalf("Run() = %d, want 3", got)
			}
			if want := "pobear: --expect needs a CSS selector\n"; stderr.String() != want {
				t.Fatalf("stderr = %q, want %q", stderr.String(), want)
			}
			if runner.gotData != nil {
				t.Fatal("runner was called, want the usage error before any run")
			}
		})
	}
}

func TestScrapeRunsJobAndMapsSuccessExitCode(t *testing.T) {
	args := cliArgs("scrape https://example.com")

	runner := &fakeRunner{result: command.RunResult{Succeeded: 1}}
	cmd := &command.Scrape{Runner: runner, Providers: providerator.New(t.TempDir())}

	got := cmd.Run(context.Background(), args, bytes.NewReader(nil), &bytes.Buffer{}, &bytes.Buffer{})

	if got != 0 {
		t.Fatalf("Run() = %d, want 0", got)
	}
	if runner.gotMode != jobspec.ModePlain {
		t.Fatalf("runner.gotMode = %v, want ModePlain", runner.gotMode)
	}
}

func TestScrapeRunnerFailureMapsToPartialFailureExitCode(t *testing.T) {
	args := cliArgs("scrape https://example.com")

	runner := &fakeRunner{result: command.RunResult{Succeeded: 1, Failed: 1, Kinds: []fault.Kind{fault.Network}}}
	cmd := &command.Scrape{Runner: runner, Providers: providerator.New(t.TempDir())}

	got := cmd.Run(context.Background(), args, bytes.NewReader(nil), &bytes.Buffer{}, &bytes.Buffer{})

	if got != 4 {
		t.Fatalf("Run() = %d, want 4 (partial failure)", got)
	}
}

func TestScrapePrintsPerFailureErrorDetail(t *testing.T) {
	args := cliArgs("scrape https://example.com")

	runner := &fakeRunner{result: command.RunResult{
		Failed: 1,
		Kinds:  []fault.Kind{fault.HTTP},
		Errors: []string{"https://example.com [http]: tiers: http status 403"},
	}}
	cmd := &command.Scrape{Runner: runner, Providers: providerator.New(t.TempDir())}

	var stderr bytes.Buffer
	got := cmd.Run(context.Background(), args, bytes.NewReader(nil), &bytes.Buffer{}, &stderr)

	if got != 5 {
		t.Fatalf("Run() = %d, want 5 (total failure)", got)
	}
	want := "https://example.com [http]: tiers: http status 403\nfetched 0, errors 1, skipped 0\n"
	if stderr.String() != want {
		t.Fatalf("stderr = %q, want %q", stderr.String(), want)
	}
}

func TestScrapeUnknownProviderOptionErrors(t *testing.T) {
	args := cliArgs("scrape https://example.com --provider bogus-provider")

	cmd := &command.Scrape{Runner: &fakeRunner{}, Providers: providerator.New(t.TempDir())}

	var stdout, stderr bytes.Buffer
	got := cmd.Run(context.Background(), args, bytes.NewReader(nil), &stdout, &stderr)

	if got != 3 {
		t.Fatalf("Run() = %d, want 3", got)
	}
	if want := "pobear: unknown provider \"bogus-provider\"\n"; stderr.String() != want {
		t.Fatalf("stderr = %q, want %q", stderr.String(), want)
	}
}

func TestScrapeBareWithTwoFieldsErrors(t *testing.T) {
	args := cliArgs("scrape https://example.com --css title=h1 --css link=a@href --bare")

	cmd := &command.Scrape{Runner: &fakeRunner{}, Providers: providerator.New(t.TempDir())}

	var stderr bytes.Buffer
	got := cmd.Run(context.Background(), args, bytes.NewReader(nil), &bytes.Buffer{}, &stderr)

	if got != 3 {
		t.Fatalf("Run() = %d, want 3 (--bare requires at most one field)", got)
	}
	if want := "pobear: --bare requires at most one extracted value, but 2 fields are set (title, link)\n"; stderr.String() != want {
		t.Fatalf("stderr = %q, want %q", stderr.String(), want)
	}
}

func TestScrapeBearIsAnAliasForBare(t *testing.T) {
	args := cliArgs("scrape https://example.com --css title=h1 --css link=a@href --bear")

	cmd := &command.Scrape{Runner: &fakeRunner{}, Providers: providerator.New(t.TempDir())}

	var stderr bytes.Buffer
	got := cmd.Run(context.Background(), args, bytes.NewReader(nil), &bytes.Buffer{}, &stderr)

	if got != 3 {
		t.Fatalf("Run() = %d, want 3 (--bear should behave exactly like --bare)", got)
	}
	if want := "pobear: --bare requires at most one extracted value, but 2 fields are set (title, link)\n"; stderr.String() != want {
		t.Fatalf("stderr = %q, want %q", stderr.String(), want)
	}
}

func TestBearFlagIsHiddenFromHelp(t *testing.T) {
	args := cliArgs("scrape --help")

	cmd := &command.Scrape{Runner: &fakeRunner{}, Providers: providerator.New(t.TempDir())}

	var stdout bytes.Buffer
	cmd.Run(context.Background(), args, bytes.NewReader(nil), &stdout, &bytes.Buffer{})

	if strings.Contains(stdout.String(), "--bear") {
		t.Fatalf("--help output = %q, want no mention of the hidden --bear alias", stdout.String())
	}
}

func TestScrapeBareWithMultipleURLsErrorsBeforeFetching(t *testing.T) {
	urlsFile := filepath.Join(t.TempDir(), "urls.txt")
	if err := os.WriteFile(urlsFile, []byte("https://a.example\nhttps://b.example\n"), 0o600); err != nil {
		t.Fatalf("writing urls file: %v", err)
	}
	args := cliArgs("scrape " + urlsFile + " --bare")

	runner := &fakeRunner{}
	cmd := &command.Scrape{Runner: runner, Providers: providerator.New(t.TempDir())}

	var stderr bytes.Buffer
	got := cmd.Run(context.Background(), args, bytes.NewReader(nil), &bytes.Buffer{}, &stderr)

	if got != 3 {
		t.Fatalf("Run() = %d, want 3 (--bare requires exactly one URL) -- same usage-error class as the two-fields case, not a runtime failure", got)
	}
	if want := "pobear: --bare requires exactly one URL to be targeted, got 2\n"; stderr.String() != want {
		t.Fatalf("stderr = %q, want %q", stderr.String(), want)
	}
	if runner.gotData != nil {
		t.Fatalf("runner was called (gotData = %q), want it never called -- both URLs would have been fetched for real before this usage error was ever reported", runner.gotData)
	}
}

func TestScrapeReportsBadCSSBeforeBare(t *testing.T) {
	args := cliArgs("scrape https://example.com --css =h1 --css link=a@href --bare")

	cmd := &command.Scrape{Runner: &fakeRunner{}, Providers: providerator.New(t.TempDir())}

	var stderr bytes.Buffer
	got := cmd.Run(context.Background(), args, bytes.NewReader(nil), &bytes.Buffer{}, &stderr)

	if got != 3 {
		t.Fatalf("Run() = %d, want 3", got)
	}
	if want := "pobear: invalid --css \"=h1\", field name is empty\n"; stderr.String() != want {
		t.Fatalf("stderr = %q, want %q", stderr.String(), want)
	}
}

func TestScrapeProviderTierOmitsProfile(t *testing.T) {
	args := cliArgs("scrape https://example.com --provider decodo")

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "decodo.yaml"), []byte(`
name: decodo
endpoint: https://data.decodo.com/v1/scrape
auth: {type: bearer, credential: token}
request: {body: {url: "{{ .URL }}"}}
response: {body: "$.html"}
`), 0o600); err != nil {
		t.Fatalf("write manifest: %v", err)
	}
	credPath := filepath.Join(t.TempDir(), "credentials")
	if err := os.WriteFile(credPath, []byte("POBEAR_PROVIDER_DECODO_TOKEN=secret\n"), 0o600); err != nil {
		t.Fatalf("write credentials: %v", err)
	}

	runner := &fakeRunner{result: command.RunResult{Succeeded: 1}}
	cmd := &command.Scrape{Runner: runner, Providers: providerator.New(dir), CredentialsPath: credPath}

	var stdout, stderr bytes.Buffer
	got := cmd.Run(context.Background(), args, bytes.NewReader(nil), &stdout, &stderr)

	if got != 0 {
		t.Fatalf("Run() = %d, want 0; stderr=%s", got, stderr.String())
	}
	if runner.gotData == nil {
		t.Fatal("runner was never called")
	}
	if strings.Contains(string(runner.gotData), "profile") {
		t.Fatalf("runner.gotData = %s, want no profile field for the provider tier", runner.gotData)
	}
}

func TestScrapeWarnsOnUnsetProviderOptions(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "decodo.yaml"), []byte(`
name: decodo
endpoint: https://data.decodo.com/v1/scrape
auth: {type: bearer, credential: token}
templates:
  - name: universal
    default: true
    options:
      - {name: geo, type: string, default: us, warnIfUnset: true}
    request: {body: {url: "{{ .URL }}", geo: "{{ .Options.geo }}"}}
  - name: plain
    options:
      - {name: locale, type: string, warnIfUnset: true}
    request: {body: {url: "{{ .URL }}", locale: "{{ .Options.locale }}"}}
response: {body: "$.html"}
`), 0o600); err != nil {
		t.Fatalf("write manifest: %v", err)
	}
	credPath := filepath.Join(t.TempDir(), "credentials")
	if err := os.WriteFile(credPath, []byte("POBEAR_PROVIDER_DECODO_TOKEN=secret\n"), 0o600); err != nil {
		t.Fatalf("write credentials: %v", err)
	}

	const (
		summary    = "fetched 1, errors 0, skipped 0\n"
		geoWarning = "pobear: warning: no geo set for decodo (template universal), using \"us\"; pass --opt geo=<value> to choose\n"
	)
	tests := []struct {
		name       string
		extra      []string
		wantStderr string
	}{
		{name: "geo not set", extra: nil, wantStderr: geoWarning + summary},
		{name: "geo set", extra: []string{"--geo", "kr"}, wantStderr: summary},
		{name: "empty geo through --opt opts out", extra: []string{"--opt", "geo="}, wantStderr: summary},
		{name: "empty --geo counts as not set", extra: []string{"--geo", ""}, wantStderr: geoWarning + summary},
		{name: "print-spec does not warn", extra: []string{"--print-spec"}, wantStderr: ""},
		{name: "provider as a ladder rung", extra: []string{"--ladder"}, wantStderr: geoWarning + summary},
		{
			name:       "option without a default",
			extra:      []string{"--template", "plain"},
			wantStderr: "pobear: warning: no locale set for decodo (template plain); pass --opt locale=<value> to choose\n" + summary,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			args := append([]string{"https://example.com", "--provider", "decodo"}, tc.extra...)
			runner := &fakeRunner{result: command.RunResult{Succeeded: 1}}
			cmd := &command.Scrape{Runner: runner, Providers: providerator.New(dir), CredentialsPath: credPath}

			var stdout, stderr bytes.Buffer
			got := cmd.Run(context.Background(), args, bytes.NewReader(nil), &stdout, &stderr)

			if got != 0 {
				t.Fatalf("Run() = %d, want 0; stderr=%s", got, stderr.String())
			}
			if stderr.String() != tc.wantStderr {
				t.Fatalf("stderr = %q, want %q", stderr.String(), tc.wantStderr)
			}
		})
	}
}

func TestScrapeHeaderFlagSetsFetchHeaders(t *testing.T) {
	args := []string{"https://example.com", "--header", "X-Custom: 1", "--header", "Authorization: Bearer xyz"}

	runner := &fakeRunner{result: command.RunResult{Succeeded: 1}}
	cmd := &command.Scrape{Runner: runner, Providers: providerator.New(t.TempDir())}

	got := cmd.Run(context.Background(), args, bytes.NewReader(nil), &bytes.Buffer{}, &bytes.Buffer{})

	if got != 0 {
		t.Fatalf("Run() = %d, want 0", got)
	}
	spec, err := jobspec.Parse(runner.gotData, jobspec.ModePlain)
	if err != nil {
		t.Fatalf("parsing the executed spec: %v", err)
	}
	if spec.Fetch.Headers["X-Custom"] != "1" {
		t.Fatalf("Fetch.Headers[X-Custom] = %q, want %q", spec.Fetch.Headers["X-Custom"], "1")
	}
	if spec.Fetch.Headers["Authorization"] != "Bearer xyz" {
		t.Fatalf("Fetch.Headers[Authorization] = %q, want %q", spec.Fetch.Headers["Authorization"], "Bearer xyz")
	}
}

func TestScrapeInvalidHeaderErrors(t *testing.T) {
	args := cliArgs("scrape https://example.com --header X-Custom")

	cmd := &command.Scrape{Runner: &fakeRunner{}, Providers: providerator.New(t.TempDir())}

	var stderr bytes.Buffer
	got := cmd.Run(context.Background(), args, bytes.NewReader(nil), &bytes.Buffer{}, &stderr)

	if got != 3 {
		t.Fatalf("Run() = %d, want 3", got)
	}
	if want := "pobear: invalid --header \"X-Custom\", want \"name: value\"\n"; stderr.String() != want {
		t.Fatalf("stderr = %q, want %q", stderr.String(), want)
	}
}

func TestScrapeDuplicateHeaderErrors(t *testing.T) {
	args := cliArgs("scrape https://example.com --header X-Custom:1 --header X-Custom:2")

	cmd := &command.Scrape{Runner: &fakeRunner{}, Providers: providerator.New(t.TempDir())}

	var stderr bytes.Buffer
	got := cmd.Run(context.Background(), args, bytes.NewReader(nil), &bytes.Buffer{}, &stderr)

	if got != 3 {
		t.Fatalf("Run() = %d, want 3", got)
	}
	if want := "pobear: --header \"X-Custom\" is set more than once\n"; stderr.String() != want {
		t.Fatalf("stderr = %q, want %q", stderr.String(), want)
	}
}

func TestScrapeCaseInsensitiveDuplicateHeaderErrors(t *testing.T) {
	args := cliArgs("scrape https://example.com --header User-Agent:a --header user-agent:b")

	cmd := &command.Scrape{Runner: &fakeRunner{}, Providers: providerator.New(t.TempDir())}

	var stderr bytes.Buffer
	got := cmd.Run(context.Background(), args, bytes.NewReader(nil), &bytes.Buffer{}, &stderr)

	if got != 3 {
		t.Fatalf("Run() = %d, want 3", got)
	}
	if want := "pobear: --header \"user-agent\" duplicates \"User-Agent\"; header names are case-insensitive\n"; stderr.String() != want {
		t.Fatalf("stderr = %q, want %q", stderr.String(), want)
	}
}

func TestScrapeMissingTargetPrintsHelp(t *testing.T) {
	args := cliArgs("scrape")

	cmd := &command.Scrape{Runner: &fakeRunner{}, Providers: providerator.New(t.TempDir())}

	var stdout, stderr bytes.Buffer
	got := cmd.Run(context.Background(), args, bytes.NewReader(nil), &stdout, &stderr)

	if got != 3 {
		t.Fatalf("Run() = %d, want 3 (missing required argument)", got)
	}
	if want := "pobear: scrape requires a URL or file argument\n"; !strings.HasPrefix(stderr.String(), want) {
		t.Fatalf("stderr = %q, want prefix %q", stderr.String(), want)
	}
	if !strings.Contains(stderr.String(), "Usage:") || !strings.Contains(stderr.String(), "Flags:") {
		t.Fatalf("stderr = %q, want it to include the command's full usage/flags help", stderr.String())
	}
	if stdout.String() != "" {
		t.Fatalf("stdout = %q, want empty", stdout.String())
	}
}

func TestScrapeProviderHelpShowsLiveSchema(t *testing.T) {
	args := cliArgs("scrape --provider decodo --help")

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "decodo.yaml"), []byte(`
name: decodo
endpoint: https://data.decodo.com/v1/scrape
auth: {type: bearer, credential: token}
templates:
  - name: universal
    default: true
    options:
      - {name: render, type: bool, default: false}
    request: {body: {url: "{{ .URL }}"}}
  - name: amazon_product
    input: query
    options:
      - {name: domain, type: enum, values: [com, co.uk, de], default: com}
    request: {body: {query: "{{ .Query }}"}}
response: {body: "$.html"}
`), 0o600); err != nil {
		t.Fatalf("write manifest: %v", err)
	}
	cmd := &command.Scrape{Runner: &fakeRunner{}, Providers: providerator.New(dir)}

	var stdout, stderr bytes.Buffer
	got := cmd.Run(context.Background(), args, bytes.NewReader(nil), &stdout, &stderr)

	if got != 0 {
		t.Fatalf("Run() = %d, want 0", got)
	}
	if want := `Provider "decodo"`; !strings.Contains(stdout.String(), want) {
		t.Fatalf("stdout = %q, want it to contain %q", stdout.String(), want)
	}
	if want := "amazon_product (input: query, use --query)"; !strings.Contains(stdout.String(), want) {
		t.Fatalf("stdout = %q, want it to list %q", stdout.String(), want)
	}
	if strings.Contains(stdout.String(), "universal (default) (input") {
		t.Fatalf("stdout = %q, want the URL template unmarked", stdout.String())
	}
}

func TestQueriesReachTheRunner(t *testing.T) {
	credPath := filepath.Join(t.TempDir(), "credentials")
	if err := os.WriteFile(credPath, []byte("POBEAR_PROVIDER_DECODO_TOKEN=secret\n"), 0o600); err != nil {
		t.Fatalf("write credentials: %v", err)
	}
	base := []string{"--provider", "decodo", "--template", "google_search", "--geo", "us"}

	tests := []struct {
		name        string
		args        []string
		outDir      bool
		wantQueries []string
	}{
		{name: "scrape", args: []string{"--query", "iphone 15", "--query", "5253396052"}, wantQueries: []string{"iphone 15", "5253396052"}},
		{name: "scrape bare", args: []string{"--query", "iphone 15", "--bare"}, wantQueries: []string{"iphone 15"}},
		{name: "scrape out dir", args: []string{"--query", "iphone 15", "--query", "a, b"}, outDir: true, wantQueries: []string{"iphone 15", "a, b"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			args := append(slices.Clone(base), tt.args...)
			if tt.outDir {
				args = append(args, "--out", t.TempDir()+"/")
			}

			runner := &fakeRunner{}
			cmd := &command.Scrape{Runner: runner, Providers: providerator.New(t.TempDir()), CredentialsPath: credPath}
			var stderr bytes.Buffer
			cmd.Run(t.Context(), args, bytes.NewReader(nil), &bytes.Buffer{}, &stderr)

			if runner.gotData == nil {
				t.Fatalf("runner was never called; stderr=%s", stderr.String())
			}
			spec, err := jobspec.Parse(runner.gotData, jobspec.ModePlain)
			if err != nil {
				t.Fatalf("parsing the spec the runner got: %v\n%s", err, runner.gotData)
			}
			if !slices.Equal(spec.Source.Queries, tt.wantQueries) || len(spec.Source.URLs) != 0 {
				t.Errorf("source = %+v, want queries %q and no URLs", spec.Source, tt.wantQueries)
			}
			if spec.Fetch.Use != "provider" || spec.Fetch.Template != "google_search" {
				t.Errorf("fetch = %+v, want use provider, template google_search", spec.Fetch)
			}
		})
	}
}
