package cli

import (
	"io"
	"os"
	"path/filepath"

	"github.com/Decodo/pobear/pkg/jobspec"
	"github.com/Decodo/pobear/services/cli/internal/command"
	"github.com/Decodo/pobear/services/cli/internal/mcpserver"
	"github.com/Decodo/pobear/services/cli/internal/providerator"
	"github.com/Decodo/pobear/services/cli/internal/telemetry"
	"github.com/Decodo/pobear/services/cli/internal/wizard"
	"github.com/Decodo/pobear/services/core"
)

func DefaultCredentialsPath() (string, error) {
	return providerator.DefaultCredentialPath()
}

func DefaultProvidersDir() (string, error) {
	return providerator.DefaultProvidersDir()
}

func DefaultBrowsersDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".pobear", "browsers"), nil
}

func DefaultTelemetryPath() (string, error) {
	return telemetry.DefaultPath()
}

type Telemetry struct {
	Path     string
	Key      string
	Endpoint string
}

func New(paths core.Paths, usage Telemetry, coreService *core.Service, version string, prompt func(label string) (string, error)) *Service {
	providers := providerator.New(paths.Providers)
	runner := command.NewJobRunner(coreService)
	recorder := telemetry.NewRecorder(telemetry.NewConsent(usage.Path), telemetry.Destination{Key: usage.Key, Endpoint: usage.Endpoint})
	mcpJobs := &command.Jobs{
		Runner:          command.NewJobRunner(core.New(paths, io.Discard)),
		Providers:       providers,
		CredentialsPath: paths.Credentials,
	}

	commands := map[string]command.Command{
		"version":   &command.Version{Version: version},
		"providers": &command.Providers{Providers: providers},
		"auth":      &command.Auth{Providers: providers, Prompt: prompt, Path: paths.Credentials},
		"scrape":    &command.Scrape{Runner: runner, Providers: providers, CredentialsPath: paths.Credentials},
		"crawl":     &command.Crawl{Runner: runner, Providers: providers, CredentialsPath: paths.Credentials},
		"run":       &command.Run{Parser: jobspecParser{}, Runner: runner, Providers: providers},
		"wizard":    &wizard.Wizard{Providers: providers, Paths: paths, Telemetry: recorder},
		"mcp":       &mcpserver.Command{Jobs: mcpJobs, Version: version, Telemetry: recorder},
		"telemetry": &command.Telemetry{Recorder: recorder},
	}

	summaries := make(map[string]string, len(commands)+1)
	for name, cmd := range commands {
		if s, ok := cmd.(command.Summarizer); ok {
			summaries[name] = s.Summary()
		}
	}
	docs := &command.Docs{Version: version, Commands: summaries}
	summaries["docs"] = docs.Summary()
	commands["docs"] = docs

	return NewService(commands, recorder, recorder)
}

type jobspecParser struct{}

func (jobspecParser) Parse(data []byte, mode jobspec.Mode) (*jobspec.Spec, error) {
	return jobspec.Parse(data, mode)
}
