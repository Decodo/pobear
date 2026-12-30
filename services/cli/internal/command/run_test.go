package command_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Decodo/pobear/pkg/fault"
	"github.com/Decodo/pobear/pkg/jobspec"
	"github.com/Decodo/pobear/services/cli/internal/command"
	"github.com/Decodo/pobear/services/cli/internal/providerator"
)

type fakeSpecParser struct {
	gotData []byte
	gotMode jobspec.Mode
	spec    *jobspec.Spec
	err     error
}

func (f *fakeSpecParser) Parse(data []byte, mode jobspec.Mode) (*jobspec.Spec, error) {
	f.gotData = data
	f.gotMode = mode
	return f.spec, f.err
}

func TestRunReadsStdinWhenPathIsDash(t *testing.T) {
	args := cliArgs("run -")

	parser := &fakeSpecParser{spec: &jobspec.Spec{Version: 1, Fetch: jobspec.Fetch{Use: "local"}}}
	cmd := &command.Run{Parser: parser, Runner: &fakeRunner{result: command.RunResult{Succeeded: 1}}}

	got := cmd.Run(context.Background(), args, strings.NewReader("version: 1"), &bytes.Buffer{}, &bytes.Buffer{})

	if got != 0 {
		t.Fatalf("Run() = %d, want 0", got)
	}
	if string(parser.gotData) != "version: 1" {
		t.Fatalf("parser.gotData = %q, want stdin's content", parser.gotData)
	}
}

func TestRunWarnsOnUnsetProviderOptions(t *testing.T) {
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
response: {body: "$.html"}
`), 0o600); err != nil {
		t.Fatalf("write manifest: %v", err)
	}

	const (
		summary    = "fetched 1, errors 0, skipped 0\n"
		geoWarning = "pobear: warning: no geo set for decodo (template universal), using \"us\"; set fetch.options.geo to choose\n"
	)
	providerSpec := func(name string, options map[string]any) *jobspec.Spec {
		return &jobspec.Spec{
			Version: 1,
			Source:  jobspec.Source{URLs: []string{"https://example.com"}},
			Fetch:   jobspec.Fetch{Use: "provider", Name: name, Options: options},
		}
	}
	tests := []struct {
		name       string
		args       string
		spec       *jobspec.Spec
		noProvider bool
		wantStderr string
	}{
		{name: "geo not set", args: "run -", spec: providerSpec("decodo", nil), wantStderr: geoWarning + summary},
		{name: "geo set", args: "run -", spec: providerSpec("decodo", map[string]any{"geo": "kr"}), wantStderr: summary},
		{name: "empty geo opts out", args: "run -", spec: providerSpec("decodo", map[string]any{"geo": ""}), wantStderr: summary},
		{
			name: "one of several providers", args: "run -",
			spec: &jobspec.Spec{Version: 1, Source: jobspec.Source{URLs: []string{"https://example.com"}}, Fetch: jobspec.Fetch{
				Ladder: jobspec.Ladder{Steps: []jobspec.Step{{Route: "local"}, {Route: "provider", Provider: "decodo"}, {Route: "provider", Provider: "decodo", Render: true}}},
			}},
			wantStderr: "pobear: warning: no geo set for decodo (template universal), using \"us\"; set fetch.providers.decodo.options.geo to choose\n" + summary,
		},
		{name: "print-spec does not warn", args: "run - --print-spec", spec: providerSpec("decodo", nil), wantStderr: ""},
		{name: "unknown provider is left to core", args: "run -", spec: providerSpec("bogus", nil), wantStderr: summary},
		{name: "no providers wired", args: "run -", spec: providerSpec("decodo", nil), noProvider: true, wantStderr: summary},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			runner := &fakeRunner{result: command.RunResult{Succeeded: 1}}
			cmd := &command.Run{Parser: &fakeSpecParser{spec: tc.spec}, Runner: runner, Providers: providerator.New(dir)}
			if tc.noProvider {
				cmd.Providers = nil
			}

			var stdout, stderr bytes.Buffer
			got := cmd.Run(context.Background(), cliArgs(tc.args), strings.NewReader("version: 1"), &stdout, &stderr)

			if got != 0 {
				t.Fatalf("Run() = %d, want 0; stderr=%s", got, stderr.String())
			}
			if stderr.String() != tc.wantStderr {
				t.Fatalf("stderr = %q, want %q", stderr.String(), tc.wantStderr)
			}
		})
	}
}

func TestRunValidationErrorPrintsSpecPrefixedMessage(t *testing.T) {
	args := cliArgs("run -")

	parser := &fakeSpecParser{err: &jobspec.ValidationError{
		Field:   "source",
		Message: "`source` must set exactly one of `urls`, `queries` or `crawl`, got none",
	}}
	cmd := &command.Run{Parser: parser, Runner: &fakeRunner{}}

	var stdout, stderr bytes.Buffer
	got := cmd.Run(context.Background(), args, strings.NewReader("fetch: {use: local}"), &stdout, &stderr)

	if got != 3 {
		t.Fatalf("Run() = %d, want 3", got)
	}
	want := "pobear: spec: `source` must set exactly one of `urls`, `queries` or `crawl`, got none\n"
	if stderr.String() != want {
		t.Fatalf("stderr = %q, want %q", stderr.String(), want)
	}
}

func TestRunNonValidationParseErrorIsFatal(t *testing.T) {
	args := cliArgs("run -")

	parser := &fakeSpecParser{err: errors.New("unexpected EOF")}
	cmd := &command.Run{Parser: parser, Runner: &fakeRunner{}}

	got := cmd.Run(context.Background(), args, strings.NewReader(""), &bytes.Buffer{}, &bytes.Buffer{})

	if got != 5 {
		t.Fatalf("Run() = %d, want 5 (fatal, not a validation error)", got)
	}
}

func TestRunPrintSpecDoesNotRunTheJob(t *testing.T) {
	args := cliArgs("run - --print-spec")

	runner := &fakeRunner{}
	parser := &fakeSpecParser{spec: &jobspec.Spec{Version: 1, Source: jobspec.Source{URLs: []string{"https://a.test"}}, Fetch: jobspec.Fetch{Use: "local"}}}
	cmd := &command.Run{Parser: parser, Runner: runner}

	got := cmd.Run(context.Background(), args, strings.NewReader("version: 1"), &bytes.Buffer{}, &bytes.Buffer{})

	if got != 0 {
		t.Fatalf("Run() = %d, want 0", got)
	}
	if runner.gotData != nil {
		t.Fatalf("runner was called, want it never called for --print-spec")
	}
}

func TestRunMissingTargetPrintsHelp(t *testing.T) {
	args := cliArgs("run")

	cmd := &command.Run{Parser: &fakeSpecParser{}, Runner: &fakeRunner{}}

	var stdout, stderr bytes.Buffer
	got := cmd.Run(context.Background(), args, bytes.NewReader(nil), &stdout, &stderr)

	if got != 3 {
		t.Fatalf("Run() = %d, want 3 (missing required argument)", got)
	}
	if want := "pobear: run requires a job spec path\n"; !strings.HasPrefix(stderr.String(), want) {
		t.Fatalf("stderr = %q, want prefix %q", stderr.String(), want)
	}
	if !strings.Contains(stderr.String(), "Usage:") || !strings.Contains(stderr.String(), "Flags:") {
		t.Fatalf("stderr = %q, want it to include the command's full usage/flags help", stderr.String())
	}
}

func TestRunValidationErrorFromTheRunnerPrintsSpecPrefixedMessage(t *testing.T) {
	args := cliArgs("run -")

	parser := &fakeSpecParser{spec: &jobspec.Spec{Version: 1, Source: jobspec.Source{Queries: []string{"iphone 15"}}, Fetch: jobspec.Fetch{Use: "provider", Name: "acme"}}}
	runner := &fakeRunner{kind: fault.Spec, err: &jobspec.ValidationError{
		Field:   "fetch.template",
		Message: "`source.queries` needs a provider template whose `input` is `query`; acme template `page` takes `url`",
	}}
	cmd := &command.Run{Parser: parser, Runner: runner}

	var stdout, stderr bytes.Buffer
	got := cmd.Run(context.Background(), args, strings.NewReader("version: 1"), &stdout, &stderr)

	if got != 3 {
		t.Fatalf("Run() = %d, want 3", got)
	}
	want := "pobear: spec: `source.queries` needs a provider template whose `input` is `query`; acme template `page` takes `url`\n"
	if stderr.String() != want {
		t.Fatalf("stderr = %q, want %q", stderr.String(), want)
	}
}

func TestRunPrintSpecKeepsBrowser(t *testing.T) {
	spec, err := jobspec.Parse([]byte("version: 1\nsource: {urls: [https://a.test]}\nfetch: {use: local, browser: chrome}\n"), jobspec.ModePlain)
	if err != nil {
		t.Fatal(err)
	}
	for _, flag := range []string{"--print-spec", "--print-spec-verbose"} {
		t.Run(flag, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			cmd := &command.Run{Parser: &fakeSpecParser{spec: spec}}

			code := cmd.Run(t.Context(), cliArgs("run - "+flag), strings.NewReader(""), &stdout, &stderr)
			if code != 0 {
				t.Fatalf("exit code %d, stderr %s", code, &stderr)
			}

			printed, err := jobspec.Parse(stdout.Bytes(), jobspec.ModePlain)
			if err != nil {
				t.Fatalf("the printed spec doesn't parse: %v\n%s", err, &stdout)
			}
			if printed.Fetch.Browser != "chrome" || printed.Fetch.Profile != "" {
				t.Errorf("browser %q, profile %q; want chrome and none", printed.Fetch.Browser, printed.Fetch.Profile)
			}
		})
	}
}
