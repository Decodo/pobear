package wizard

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"strconv"

	tea "github.com/charmbracelet/bubbletea"
	"gopkg.in/yaml.v3"

	"github.com/Decodo/pobear/pkg/jobspec"
	"github.com/Decodo/pobear/services/cli/internal/command"
	"github.com/Decodo/pobear/services/cli/internal/jobgen"
	"github.com/Decodo/pobear/services/cli/internal/providerator"
	"github.com/Decodo/pobear/services/core"
)

func buildJobSpec(state formState, providersDir string) (*jobspec.Spec, error) {
	concurrency, _ := strconv.Atoi(state.concurrency)
	retries, _ := strconv.Atoi(state.retries)

	if state.providerName != "" {
		manifests, err := providerator.New(providersDir).Load()
		if err != nil {
			return nil, err
		}
		if templateTakesQuery(manifests, state.fetchConfig) {
			return buildQueryJobSpec(state, providersDir, concurrency, retries)
		}
	}

	in, err := buildFetchInput(state.fetchConfig, providersDir, false)
	if err != nil {
		return nil, err
	}

	in.URLs, in.Timeout, in.Stages, in.SinkUse = urlList(state), "30s", buildStages(state.extractConfig), "stdout"
	in.Concurrency, in.Retries = &concurrency, &retries
	return jobgen.Build(in)
}

func buildQueryJobSpec(state formState, providersDir string, concurrency, retries int) (*jobspec.Spec, error) {
	templateName, options, err := resolveProviderOptions(state.fetchConfig, providersDir, false)
	if err != nil {
		return nil, err
	}
	return jobgen.Build(jobgen.Input{
		Queries:     urlList(state),
		FetchUse:    "provider",
		Provider:    state.providerName,
		Template:    templateName,
		Options:     options,
		Timeout:     "30s",
		Stages:      buildStages(state.extractConfig),
		Concurrency: &concurrency,
		Retries:     &retries,
		SinkUse:     "stdout",
	})
}

func urlList(state formState) []string {
	return nonBlankLines(state.url)
}

func doSave(state formState, providersDir string) string {
	spec, err := buildJobSpec(state, providersDir)
	if err != nil {
		return formError(err)
	}
	data, err := yaml.Marshal(spec)
	if err != nil {
		return "✗ " + err.Error()
	}
	if err := os.WriteFile(savedJobFilename, data, 0o600); err != nil {
		return "✗ " + err.Error()
	}
	return "✓ saved to " + savedJobFilename
}

func doRun(ctx context.Context, state formState, paths core.Paths, progress *runProgress) (string, []resultRow) {
	spec, err := buildJobSpec(state, paths.Providers)
	if err != nil {
		return formError(err), nil
	}
	data, err := yaml.Marshal(spec)
	if err != nil {
		return "✗ " + err.Error(), nil
	}

	var captured bytes.Buffer
	var out io.Writer = &captured
	if progress != nil {
		out = &countingWriter{out: &captured, counter: &progress.completed}
	}

	runner := command.NewJobRunner(core.New(paths, out))
	result, _, err := runner.Run(ctx, data, jobspec.ModePlain)
	if err != nil {
		return formError(err), nil
	}

	rows := buildResultRows(result.Items, parseSinkItems(captured.Bytes()), state.extract == "bare")

	msg := fmt.Sprintf("fetched %d, errors %d, skipped %d", result.Succeeded, result.Failed, result.Skipped)
	if result.Failed > 0 {
		return "✗ " + msg, rows
	}
	return "✓ " + msg, rows
}

func startRun(s session, state formState, progress *runProgress) tea.Cmd {
	return func() tea.Msg {
		if !s.jobs.begin() {
			return nil
		}
		defer s.jobs.done()
		return s.countedRun(func(ctx context.Context) (string, []resultRow) {
			return doRun(ctx, state, s.paths, progress)
		})
	}
}
