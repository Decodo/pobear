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
	"github.com/Decodo/pobear/services/core"
)

func buildCrawlJobSpec(state crawlFormState, providersDir string) (*jobspec.Spec, error) {
	concurrency, _ := strconv.Atoi(state.concurrency)
	retries, _ := strconv.Atoi(state.retries)
	rps, _ := strconv.Atoi(state.rps)
	depth, _ := strconv.Atoi(state.depth)
	maxPages, _ := strconv.Atoi(state.maxPages)

	in, err := buildFetchInput(state.fetchConfig, providersDir, true)
	if err != nil {
		return nil, err
	}

	in.Crawl = &jobgen.CrawlInput{
		Depth:    depth,
		MaxPages: &maxPages,
		Scope:    state.scope,
		Sitemap:  state.sitemap == "true",
		Robots:   state.robots,
	}

	in.URLs, in.Timeout, in.Stages, in.SinkUse = []string{state.startingURL}, "30s", buildStages(state.extractConfig), "stdout"
	in.Concurrency, in.RPS, in.Retries = &concurrency, &rps, &retries
	return jobgen.Build(in)
}

func doCrawlSave(state crawlFormState, providersDir string) string {
	spec, err := buildCrawlJobSpec(state, providersDir)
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

func doCrawlRun(ctx context.Context, state crawlFormState, paths core.Paths, progress *runProgress) (string, []resultRow) {
	spec, err := buildCrawlJobSpec(state, paths.Providers)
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

func startCrawlRun(s session, state crawlFormState, progress *runProgress) tea.Cmd {
	return func() tea.Msg {
		if !s.jobs.begin() {
			return nil
		}
		defer s.jobs.done()
		return s.countedRun(func(ctx context.Context) (string, []resultRow) {
			return doCrawlRun(ctx, state, s.paths, progress)
		})
	}
}
