// Package wizard implements the `pobear wizard` full-screen reactive
// terminal UI. See docs/CLI_REFERENCE.md's wizard section.
package wizard

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"math/rand"
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/Decodo/pobear/browsers"
	"github.com/Decodo/pobear/pkg/browser"
	"github.com/Decodo/pobear/pkg/provider"
	"github.com/Decodo/pobear/services/cli/internal/command"
	"github.com/Decodo/pobear/services/cli/internal/providerator"
	"github.com/Decodo/pobear/services/cli/internal/telemetry"
	"github.com/Decodo/pobear/services/core"
)

type Wizard struct {
	Providers *providerator.Providerator
	Paths     core.Paths
	Telemetry *telemetry.Recorder
}

func (w *Wizard) Run(ctx context.Context, _ []string, stdin io.Reader, stdout, stderr io.Writer) int {
	bareEasterEgg = rand.Intn(1000) == 0 //nolint:gosec // cosmetic easter egg, not security-sensitive
	ctx, release := command.WithInterrupt(ctx, func() {})
	jobs := &jobTracker{}
	var telemetryDebug bytes.Buffer
	s := session{ctx: ctx, paths: w.Paths, browsers: browserNames(w.Paths.Browsers), jobs: jobs, telemetry: w.Telemetry.WithOut(&telemetryDebug)}
	p := tea.NewProgram(newApp(newModel(w.providerManifests(), s)),
		tea.WithContext(ctx),
		tea.WithoutSignalHandler(),
		tea.WithInput(stdin),
		tea.WithOutput(stdout),
		tea.WithAltScreen(),
	)
	_, err := p.Run()
	code, stopped := command.InterruptCode(ctx)
	running := jobs.stop()
	release()
	if running > 0 {
		fmt.Fprintln(stderr, command.StoppingMessage)
		jobs.wait()
	}
	_, _ = telemetryDebug.WriteTo(stderr)
	if stopped {
		return code
	}
	if err != nil {
		fmt.Fprintf(stderr, "pobear: %v\n", err)
		return 1
	}
	return 0
}

func (*Wizard) Summary() string { return "Launch the interactive full-screen wizard" }

func browserNames(dir string) []string {
	manifests, err := browser.LoadMerged(browsers.FS, dir)
	if err != nil {
		manifests, err = browser.LoadFS(browsers.FS)
	}
	if err != nil {
		return nil
	}
	names := make([]string, len(manifests))
	for i, m := range manifests {
		names[i] = m.Name
	}
	return names
}

func (w *Wizard) providerManifests() []*provider.Manifest {
	if w.Providers == nil {
		return nil
	}
	manifests, err := w.Providers.Load()
	if err != nil {
		return nil
	}
	slices.SortFunc(manifests, func(a, b *provider.Manifest) int { return strings.Compare(a.Name, b.Name) })
	return manifests
}
