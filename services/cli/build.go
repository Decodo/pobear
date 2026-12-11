package cli

import (
	"io"

	"github.com/Decodo/pobear/pkg/jobspec"
	"github.com/Decodo/pobear/services/cli/internal/command"
	"github.com/Decodo/pobear/services/cli/internal/mcpserver"
	"github.com/Decodo/pobear/services/cli/internal/providerator"
	"github.com/Decodo/pobear/services/cli/internal/wizard"
	"github.com/Decodo/pobear/services/core"
)

func DefaultCredentialsPath() (string, error) {
	return providerator.DefaultCredentialPath()
}

func DefaultProvidersDir() (string, error) {
	return providerator.DefaultProvidersDir()
}

func New(providersDir string, coreService *core.Service, credentialsPath, version string, prompt func(label string) (string, error)) *Service {
	providers := providerator.New(providersDir)
	runner := command.NewJobRunner(coreService)
	mcpJobs := &command.Jobs{
		Runner:          command.NewJobRunner(core.New(providersDir, credentialsPath, io.Discard)),
		Providers:       providers,
		CredentialsPath: credentialsPath,
	}

	commands := map[string]command.Command{
		"version":   &command.Version{Version: version},
		"providers": &command.Providers{Providers: providers},
		"auth":      &command.Auth{Providers: providers, Prompt: prompt, Path: credentialsPath},
		"scrape":    &command.Scrape{Runner: runner, Providers: providers, CredentialsPath: credentialsPath},
		"crawl":     &command.Crawl{Runner: runner, Providers: providers, CredentialsPath: credentialsPath},
		"run":       &command.Run{Parser: jobspecParser{}, Runner: runner, Providers: providers},
		"wizard":    &wizard.Wizard{Providers: providers, CredentialsPath: credentialsPath},
		"mcp":       &mcpserver.Command{Jobs: mcpJobs, Version: version},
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

	return NewService(commands)
}

type jobspecParser struct{}

func (jobspecParser) Parse(data []byte, mode jobspec.Mode) (*jobspec.Spec, error) {
	return jobspec.Parse(data, mode)
}
