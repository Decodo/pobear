// Command pobear builds the pobear binary, wiring the cli, rpc, and core
// services together (including the hidden `__rpc` subcommand).
//
// See docs/PROJECT_STRUCTURE.md for how this fits together.
package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"golang.org/x/term"

	"github.com/Decodo/pobear/services/cli"
	"github.com/Decodo/pobear/services/core"
)

var (
	version           = "dev"
	telemetryKey      = ""
	telemetryEndpoint = "https://eu.i.posthog.com"
)

func main() {
	os.Exit(run())
}

func run() int {
	paths, err := resolvePaths()
	if err != nil {
		fmt.Fprintf(os.Stderr, "pobear: %v\n", err)
		return 5
	}

	telemetryPath, err := cli.DefaultTelemetryPath()
	if err != nil {
		fmt.Fprintf(os.Stderr, "pobear: %v\n", err)
		return 5
	}

	coreService := core.New(paths, os.Stdout)
	cliService := cli.New(paths, cli.Telemetry{Path: telemetryPath, Key: telemetryKey, Endpoint: telemetryEndpoint}, coreService, version, termPrompt)

	return cliService.Run(context.Background(), os.Args[1:], os.Stdin, os.Stdout, os.Stderr)
}

func resolvePaths() (core.Paths, error) {
	providers, err := dirFromEnv("POBEAR_PROVIDERS_DIR", cli.DefaultProvidersDir)
	if err != nil {
		return core.Paths{}, err
	}
	browsers, err := dirFromEnv("POBEAR_BROWSERS_DIR", cli.DefaultBrowsersDir)
	if err != nil {
		return core.Paths{}, err
	}
	credentials, err := cli.DefaultCredentialsPath()
	if err != nil {
		return core.Paths{}, err
	}
	return core.Paths{Providers: providers, Browsers: browsers, Credentials: credentials}, nil
}

func dirFromEnv(name string, fallback func() (string, error)) (string, error) {
	if dir := os.Getenv(name); dir != "" {
		return dir, nil
	}
	return fallback()
}

func termPrompt(label string) (string, error) {
	fmt.Fprintf(os.Stderr, "%s: ", label)

	fd := int(os.Stdin.Fd())
	if term.IsTerminal(fd) {
		secret, err := term.ReadPassword(fd)
		fmt.Fprintln(os.Stderr)
		if err != nil {
			return "", err
		}
		return string(secret), nil
	}

	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	return strings.TrimRight(line, "\r\n"), nil
}
