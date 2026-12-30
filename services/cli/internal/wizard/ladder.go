package wizard

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/Decodo/pobear/pkg/jobspec"
	"github.com/Decodo/pobear/pkg/provider"
	"github.com/Decodo/pobear/services/cli/internal/jobgen"
	"github.com/Decodo/pobear/services/cli/internal/providerator"
)

var (
	ladderPath    = regexp.MustCompile(`^fetch\.(ladder(\[\d+\])?|proxy|name)$`)
	ladderStepRef = regexp.MustCompile("`fetch\\.ladder(\\[\\d+\\])?`")
	ladderLabels  = strings.NewReplacer(
		"needs `fetch.proxy`", "needs Proxy to be set up",
		"needs `fetch.name`", "needs Provider to be set up",
		"`fetch.proxy`", "Proxy",
		"`fetch.name`", "Provider",
	)
)

func ladderSteps(c fetchConfig) ([]jobspec.Step, error) {
	if strings.TrimSpace(c.ladder) == "" {
		return nil, nil
	}
	var steps []jobspec.Step
	for part := range strings.SplitSeq(c.ladder, ",") {
		step, err := jobspec.ParseStep(strings.TrimSpace(part))
		if err != nil {
			return nil, fmt.Errorf("Ladder: %w", err) //nolint:staticcheck // starts with the form's own label
		}
		steps = append(steps, step)
	}
	return steps, nil
}

func checkLadder(c fetchConfig) error {
	steps, err := ladderSteps(c)
	switch {
	case err != nil:
		return err
	case c.browser != "":
		return errors.New("Browser can't be combined with Ladder: name it in a step, e.g. local+chrome") //nolint:staticcheck // starts with the form's own label
	case c.localConfigured && !slices.ContainsFunc(steps, func(s jobspec.Step) bool { return s.Route == "local" }):
		return errors.New("Local isn't used by any step in Ladder") //nolint:staticcheck // starts with the form's own label
	}
	return nil
}

func (c fetchConfig) providerNames() []string {
	var names []string
	if c.providerName != "" {
		names = append(names, c.providerName)
	}
	steps, _ := ladderSteps(c)
	for _, step := range steps {
		if step.Provider != "" && !slices.Contains(names, step.Provider) {
			names = append(names, step.Provider)
		}
	}
	return names
}

func buildFetchInput(c fetchConfig, providersDir string, urlTemplatesOnly bool) (jobgen.Input, error) {
	if err := checkTiers(c); err != nil {
		return jobgen.Input{}, err
	}
	steps, err := ladderSteps(c)
	if err != nil {
		return jobgen.Input{}, err
	}

	in := jobgen.Input{Steps: steps, Proxy: c.proxyURL, Provider: c.providerName, Browser: c.browser}
	usesProfile := c.browser == ""
	if len(steps) > 0 {
		usesProfile = slices.ContainsFunc(steps, func(s jobspec.Step) bool { return s.Route != "provider" && s.Browser == "" })
	} else {
		in.FetchUse, in.Ladder = resolveFetchUseAndLadder(c)
	}
	if usesProfile && (c.localConfigured || c.proxyURL != "") {
		in.Profile = c.profile
	}
	if c.providerName != "" {
		if in.Template, in.Options, err = resolveProviderOptions(c, providersDir, urlTemplatesOnly); err != nil {
			return jobgen.Input{}, err
		}
		if len(steps) > 0 && in.Template != "" {
			if err := checkDefaultTemplate(providersDir, c.providerName, in.Template); err != nil {
				return jobgen.Input{}, err
			}
			in.Template = ""
		}
	}
	return in, nil
}

func checkDefaultTemplate(providersDir, name, template string) error {
	manifests, err := providerator.New(providersDir).Load()
	if err != nil {
		return err
	}
	m, ok := providerator.Lookup(manifests, name)
	if !ok {
		return fmt.Errorf("unknown provider %q", name)
	}
	rt, err := provider.ResolveTemplate(m, "")
	switch {
	case err != nil:
		return fmt.Errorf("Ladder can't use %s: none of its templates is the default", name) //nolint:staticcheck // starts with the form's own label
	case rt.Input == provider.InputQuery:
		return fmt.Errorf("Ladder can't use %s: its default template takes a query", name) //nolint:staticcheck // starts with the form's own label
	case rt.Name != template:
		return fmt.Errorf("Ladder only works with the default template: set Template to %s", rt.Name) //nolint:staticcheck // starts with the form's own label
	}
	return nil
}
