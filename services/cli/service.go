package cli

import (
	"context"
	"fmt"
	"io"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/Decodo/pobear/pkg/exitcode"
	"github.com/Decodo/pobear/services/cli/internal/command"
	"github.com/Decodo/pobear/services/cli/internal/telemetry"
)

type Service struct {
	commands map[string]command.Command
	consent  ConsentAsker
	recorder *telemetry.Recorder
}

type ConsentAsker interface {
	AskOnce(stdin io.Reader, stdout, stderr io.Writer)
}

func NewService(commands map[string]command.Command, consent ConsentAsker, recorder *telemetry.Recorder) *Service {
	return &Service{commands: commands, consent: consent, recorder: recorder}
}

func (s *Service) Run(ctx context.Context, argv []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(argv) == 0 {
		argv = []string{"wizard"}
	}

	name, args := argv[0], argv[1:]
	if name == "--help" || name == "-h" || name == "help" {
		printHelp(stdout, s.commands)
		return exitcode.Success
	}
	if name == "--version" || name == "-v" {
		name = "version"
	}

	cmd, ok := s.commands[name]
	if !ok {
		fmt.Fprintf(stderr, "pobear: unknown command %q\n", name)
		return exitcode.UsageError
	}
	defer s.finishSending(ctx)
	if !startsRun(name, args) {
		return cmd.Run(ctx, args, stdin, stdout, stderr)
	}

	if !readsSpecFromStdin(name, args) {
		s.consent.AskOnce(stdin, stdout, stderr)
	}
	if name == "wizard" {
		return cmd.Run(ctx, args, stdin, stdout, stderr)
	}
	ctx, run := s.recorder.WithOut(stderr).Begin(ctx)
	code := cmd.Run(ctx, args, stdin, stdout, stderr)
	run.End(code)
	return code
}

func (s *Service) finishSending(ctx context.Context) {
	ctx, release := command.WithInterrupt(ctx, func() {})
	defer release()
	s.recorder.Flush(ctx)
}

func readsSpecFromStdin(name string, args []string) bool {
	return name == "run" && slices.Contains(args, "-")
}

func startsRun(name string, args []string) bool {
	switch name {
	case "scrape", "crawl", "run", "wizard":
	default:
		return false
	}
	return !slices.ContainsFunc(args, onlyPrints)
}

func onlyPrints(arg string) bool {
	name, value, hasValue := strings.Cut(arg, "=")
	switch name {
	case "-h", "--help", "--print-spec", "--print-spec-verbose":
	default:
		return false
	}
	on, err := strconv.ParseBool(value)
	return !hasValue || err != nil || on
}

func printHelp(stdout io.Writer, commands map[string]command.Command) {
	names := make([]string, 0, len(commands))
	for name := range commands {
		names = append(names, name)
	}
	sort.Strings(names)

	fmt.Fprintln(stdout, "pobear - short for polar bear")
	fmt.Fprintln(stdout)
	fmt.Fprintln(stdout, "Usage:")
	fmt.Fprintln(stdout, "  pobear <command> [flags]")
	fmt.Fprintln(stdout)
	width := 0
	for _, name := range names {
		if len(name) > width {
			width = len(name)
		}
	}

	fmt.Fprintln(stdout, "Commands:")
	for _, name := range names {
		if s, ok := commands[name].(command.Summarizer); ok {
			fmt.Fprintf(stdout, "  %-*s  %s\n", width, name, s.Summary())
			continue
		}
		fmt.Fprintf(stdout, "  %s\n", name)
	}
	fmt.Fprintln(stdout)
	fmt.Fprintln(stdout, "Scripts and agents: run `pobear docs --json` for the output contract, exit codes and recipes.")
}
