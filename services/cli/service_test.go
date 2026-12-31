package cli_test

import (
	"bytes"
	"context"
	"io"
	"strings"
	"testing"

	"github.com/Decodo/pobear/services/cli"
	"github.com/Decodo/pobear/services/cli/internal/command"
)

type fakeCommand struct {
	gotArgs  []string
	gotStdin io.Reader
	exitCode int
}

func (f *fakeCommand) Run(_ context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	f.gotArgs = args
	f.gotStdin = stdin
	stdout.Write([]byte("ran\n")) //nolint:gosec,errcheck // test fake writing to a caller-supplied io.Writer, always a *bytes.Buffer in this file's tests; Write never errors here
	return f.exitCode
}

type fakeConsent struct{ asked int }

func (f *fakeConsent) AskOnce(io.Reader, io.Writer, io.Writer) { f.asked++ }

func TestServiceAsksForConsentOnlyBeforeARun(t *testing.T) {
	cases := []struct {
		argv string
		want int
	}{
		{argv: "", want: 1},
		{argv: "wizard", want: 1},
		{argv: "scrape https://a.test", want: 1},
		{argv: "scrape --nope", want: 1},
		{argv: "crawl https://a.test", want: 1},
		{argv: "run job.yaml", want: 1},
		{argv: "run -", want: 0},
		{argv: "scrape --help", want: 0},
		{argv: "scrape -h", want: 0},
		{argv: "scrape https://a.test --print-spec", want: 0},
		{argv: "scrape https://a.test --print-spec-verbose", want: 0},
		{argv: "scrape https://a.test --print-spec=false", want: 1},
		{argv: "mcp", want: 0},
		{argv: "version", want: 0},
		{argv: "telemetry status", want: 0},
		{argv: "--help", want: 0},
		{argv: "bogus", want: 0},
	}
	for _, c := range cases {
		t.Run(c.argv, func(t *testing.T) {
			consent := &fakeConsent{}
			commands := map[string]command.Command{}
			for _, name := range strings.Fields("wizard scrape crawl run mcp version telemetry") {
				commands[name] = &fakeCommand{}
			}
			cli.NewService(commands, consent, nil).Run(context.Background(), strings.Fields(c.argv), bytes.NewReader(nil), &bytes.Buffer{}, &bytes.Buffer{})
			if consent.asked != c.want {
				t.Errorf("asked %d times, want %d", consent.asked, c.want)
			}
		})
	}
}

func TestServiceDispatchesToRegisteredCommand(t *testing.T) {
	argv := strings.Fields("scrape https://a.test --depth 2")

	fake := &fakeCommand{exitCode: 0}
	svc := cli.NewService(map[string]command.Command{"scrape": fake}, &fakeConsent{}, nil)

	var stdout, stderr bytes.Buffer
	got := svc.Run(context.Background(), argv, bytes.NewReader(nil), &stdout, &stderr)

	if got != 0 {
		t.Fatalf("Run() = %d, want 0", got)
	}
	if want := []string{"https://a.test", "--depth", "2"}; !equalStrings(fake.gotArgs, want) {
		t.Fatalf("command received args %v, want %v", fake.gotArgs, want)
	}
	if stdout.String() != "ran\n" {
		t.Fatalf("stdout = %q, want %q", stdout.String(), "ran\n")
	}
}

func TestServicePassesThroughCommandExitCode(t *testing.T) {
	argv := strings.Fields("run job.yaml")

	fake := &fakeCommand{exitCode: 4}
	svc := cli.NewService(map[string]command.Command{"run": fake}, &fakeConsent{}, nil)

	got := svc.Run(context.Background(), argv, bytes.NewReader(nil), &bytes.Buffer{}, &bytes.Buffer{})

	if got != 4 {
		t.Fatalf("Run() = %d, want 4", got)
	}
}

func TestServiceUnknownCommand(t *testing.T) {
	argv := strings.Fields("bogus")

	svc := cli.NewService(map[string]command.Command{"scrape": &fakeCommand{}}, &fakeConsent{}, nil)

	var stdout, stderr bytes.Buffer
	got := svc.Run(context.Background(), argv, bytes.NewReader(nil), &stdout, &stderr)

	if got != 3 {
		t.Fatalf("Run() = %d, want 3 (usage error)", got)
	}
	if stdout.String() != "" {
		t.Fatalf("stdout = %q, want empty", stdout.String())
	}
	if want := "pobear: unknown command \"bogus\"\n"; stderr.String() != want {
		t.Fatalf("stderr = %q, want %q", stderr.String(), want)
	}
}

func TestServiceNoArgsDispatchesToWizard(t *testing.T) {
	fake := &fakeCommand{exitCode: 0}
	svc := cli.NewService(map[string]command.Command{"wizard": fake}, &fakeConsent{}, nil)

	var stdout bytes.Buffer
	got := svc.Run(context.Background(), nil, bytes.NewReader(nil), &stdout, &bytes.Buffer{})

	if got != 0 {
		t.Fatalf("Run() = %d, want 0", got)
	}
	if len(fake.gotArgs) != 0 {
		t.Fatalf("wizard command got args %v, want none", fake.gotArgs)
	}
	if stdout.String() != "ran\n" {
		t.Fatalf("stdout = %q, want the wizard command to have run", stdout.String())
	}
}

func TestServiceNoArgsWithoutWizardRegisteredErrors(t *testing.T) {
	svc := cli.NewService(map[string]command.Command{"scrape": &fakeCommand{}}, &fakeConsent{}, nil)

	var stderr bytes.Buffer
	got := svc.Run(context.Background(), nil, bytes.NewReader(nil), &bytes.Buffer{}, &stderr)

	if got != 3 {
		t.Fatalf("Run() = %d, want 3", got)
	}
	if want := "pobear: unknown command \"wizard\"\n"; stderr.String() != want {
		t.Fatalf("stderr = %q, want %q", stderr.String(), want)
	}
}

func TestServiceHelpFlagListsRegisteredCommands(t *testing.T) {
	argv := strings.Fields("--help")

	svc := cli.NewService(map[string]command.Command{"scrape": &fakeCommand{}, "auth": &fakeCommand{}}, &fakeConsent{}, nil)

	var stdout, stderr bytes.Buffer
	got := svc.Run(context.Background(), argv, bytes.NewReader(nil), &stdout, &stderr)

	if got != 0 {
		t.Fatalf("Run() = %d, want 0", got)
	}
	if stderr.String() != "" {
		t.Fatalf("stderr = %q, want empty", stderr.String())
	}
	if !strings.Contains(stdout.String(), "  auth\n") || !strings.Contains(stdout.String(), "  scrape\n") {
		t.Fatalf("stdout = %q, want it to list both registered commands", stdout.String())
	}
}

func TestServiceVersionFlagRunsVersionCommand(t *testing.T) {
	for _, flag := range []string{"--version", "-v"} {
		t.Run(flag, func(t *testing.T) {
			version := &fakeCommand{}
			svc := cli.NewService(map[string]command.Command{"version": version}, &fakeConsent{}, nil)

			var stdout, stderr bytes.Buffer
			got := svc.Run(context.Background(), []string{flag}, bytes.NewReader(nil), &stdout, &stderr)

			if got != 0 {
				t.Fatalf("Run() = %d, want 0", got)
			}
			if stdout.String() != "ran\n" {
				t.Fatalf("stdout = %q, want the version command to have run", stdout.String())
			}
		})
	}
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
