package wizard

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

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

	fetchUse, ladder := resolveFetchUseAndLadder(state.fetchConfig)
	if fetchUse == "" {
		return nil, fmt.Errorf("configure at least one of Local/Proxy/Provider")
	}

	profile, proxy, providerName, templateName := "", "", "", ""
	var options map[string]any
	if state.localConfigured || state.proxyURL != "" {
		profile = state.profile
	}
	if state.proxyURL != "" {
		proxy = state.proxyURL
	}
	if state.providerName != "" {
		providerName = state.providerName
		var err error
		templateName, options, err = resolveProviderOptions(state.fetchConfig, providersDir, false)
		if err != nil {
			return nil, err
		}
	}

	in := jobgen.Input{
		URLs:        urlList(state),
		FetchUse:    fetchUse,
		Ladder:      ladder,
		Proxy:       proxy,
		Provider:    providerName,
		Template:    templateName,
		Options:     options,
		Profile:     profile,
		Timeout:     "30s",
		Stages:      buildStages(state.extractConfig),
		Concurrency: &concurrency,
		Retries:     &retries,
		SinkUse:     "stdout",
	}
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
	lines := strings.Split(state.url, "\n")
	urls := make([]string, 0, len(lines))
	for _, line := range lines {
		if line = strings.TrimSpace(line); line != "" {
			urls = append(urls, line)
		}
	}
	return urls
}

func doSave(state formState, providersDir string) string {
	spec, err := buildJobSpec(state, providersDir)
	if err != nil {
		return "✗ " + err.Error()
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

func doRun(ctx context.Context, state formState, providersDir, credentialsPath string, progress *runProgress) (string, []resultRow) {
	spec, err := buildJobSpec(state, providersDir)
	if err != nil {
		return "✗ " + err.Error(), nil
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

	runner := command.NewJobRunner(core.New(providersDir, credentialsPath, out))
	result, _, err := runner.Run(ctx, data, jobspec.ModePlain)
	if err != nil {
		return "✗ " + err.Error(), nil
	}

	rows := buildResultRows(result.Items, parseSinkItems(captured.Bytes()), state.extract == "bare")

	msg := fmt.Sprintf("fetched %d, errors %d, skipped %d", result.Succeeded, result.Failed, result.Skipped)
	if result.Failed > 0 {
		return "✗ " + msg, rows
	}
	return "✓ " + msg, rows
}

func startRun(ctx context.Context, state formState, providersDir, credentialsPath string, progress *runProgress) tea.Cmd {
	return func() tea.Msg {
		status, rows := doRun(ctx, state, providersDir, credentialsPath, progress)
		return runFinishedMsg{status: status, rows: rows}
	}
}
