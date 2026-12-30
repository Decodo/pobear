package command

import (
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/Decodo/pobear/pkg/exitcode"
	"github.com/Decodo/pobear/pkg/jobspec"
	"github.com/Decodo/pobear/pkg/provider"
	"github.com/Decodo/pobear/services/cli/internal/providerator"
)

type ladderFlag struct {
	climb bool
	steps []jobspec.Step
}

func (*ladderFlag) Type() string { return "steps" }

func (l *ladderFlag) String() string {
	if len(l.steps) == 0 {
		return strconv.FormatBool(l.climb)
	}
	names := make([]string, len(l.steps))
	for i, step := range l.steps {
		names[i] = step.String()
	}
	return strings.Join(names, ",")
}

func (l *ladderFlag) Set(value string) error {
	if climb, err := strconv.ParseBool(value); err == nil {
		*l = ladderFlag{climb: climb}
		return nil
	}
	var steps []jobspec.Step
	for part := range strings.SplitSeq(value, ",") {
		step, err := jobspec.ParseStep(strings.TrimSpace(part))
		if err != nil {
			return err
		}
		steps = append(steps, step)
	}
	*l = ladderFlag{steps: steps}
	return nil
}

func (l *ladderFlag) checkArgs(args []string) error {
	if !l.climb {
		return nil
	}
	if len(args) == 1 {
		if _, err := os.Stat(args[0]); err == nil {
			return nil
		}
	}
	var steps []string
	for _, arg := range args {
		steps = append(steps, stepNames(arg)...)
	}
	if len(steps) == 0 {
		return nil
	}
	return newCLIError(exitcode.UsageError, "--ladder needs an = before its steps: --ladder=%s", strings.Join(steps, ","))
}

func stepNames(arg string) []string {
	var names []string
	for part := range strings.SplitSeq(arg, ",") {
		if part = strings.TrimSpace(part); part == "" {
			continue
		}
		if _, err := jobspec.ParseStep(part); err != nil && len(names) == 0 {
			return nil
		}
		names = append(names, part)
	}
	return names
}

type stepsInput struct {
	steps     []jobspec.Step
	providers map[string]jobspec.ProviderSettings
	warnings  []string
}

func resolveSteps(p JobParams, providers *providerator.Providerator, credentialsPath string, source itemSource, requireCredential bool) (stepsInput, *cliError) {
	switch {
	case p.Browser != "" || p.BrowserSet:
		return stepsInput{}, newCLIError(exitcode.UsageError, "--browser can't be combined with steps in --ladder: name the browser in a step, e.g. local+chrome")
	case p.Render:
		return stepsInput{}, newCLIError(exitcode.UsageError, "--render can't be combined with steps in --ladder: add it to a step, e.g. local+chrome or provider+decodo+render")
	case p.Template != "":
		return stepsInput{}, newCLIError(exitcode.UsageError, "--template can't be combined with steps in --ladder: a provider step uses the provider's default template")
	}

	in := stepsInput{steps: slices.Clone(p.Steps)}
	var names []string
	for i, step := range in.steps {
		if step.Route != "provider" {
			continue
		}
		if step.Provider == "" {
			if p.Provider == "" {
				return stepsInput{}, newCLIError(exitcode.UsageError, "step %q in --ladder needs --provider, or a provider's name in the step, e.g. provider+decodo", step)
			}
			if p.Provider == jobspec.RenderOption {
				return stepsInput{}, newCLIError(exitcode.UsageError, "a provider named %q can't be used by the step %q in --ladder; rename it in its manifest", p.Provider, step)
			}
			in.steps[i].Provider = p.Provider
		}
		if name := in.steps[i].Provider; !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	if p.Provider != "" && !slices.Contains(names, p.Provider) {
		return stepsInput{}, newCLIError(exitcode.UsageError, "--provider isn't used by any step in --ladder; add the step provider+%s", p.Provider)
	}
	if len(names) == 0 {
		if flag := providerOnlyFlag(p); flag != "" {
			return stepsInput{}, newCLIError(exitcode.UsageError, "%s needs a provider step in --ladder, e.g. provider+decodo", flag)
		}
		return in, nil
	}

	opts, cerr := splitOptions(p.Opts, names)
	if cerr != nil {
		return stepsInput{}, cerr
	}
	if p.Geo != "" && len(names) > 1 {
		return stepsInput{}, newCLIError(exitcode.UsageError, "--geo doesn't say which provider it's for (%s); use e.g. --opt %s.geo=%s", strings.Join(names, ", "), names[0], p.Geo)
	}

	in.providers = map[string]jobspec.ProviderSettings{}
	for _, name := range names {
		hint := optFlagHint
		if len(names) > 1 {
			hint = func(option string) string { return optFlagHint(name + "." + option) }
		}
		merged := mergeOptions(false, p.Geo, opts[name])
		rt, cerr := checkStepTemplate(providers, name, merged)
		if cerr != nil {
			return stepsInput{}, cerr
		}
		_, renderSet := merged[jobspec.RenderOption]
		renderedBySteps := !renderSet && alwaysRenders(in.steps, name) &&
			slices.ContainsFunc(rt.Options, func(o provider.Option) bool { return o.Name == jobspec.RenderOption && o.Type == "bool" })
		if renderedBySteps {
			merged = maps.Clone(merged)
			if merged == nil {
				merged = map[string]string{}
			}
			merged[jobspec.RenderOption] = "true"
		}
		options, warnings, cerr := resolveProviderOptions(providers, credentialsPath, name, "", source, merged, requireCredential, hint)
		if cerr != nil {
			return stepsInput{}, cerr
		}
		if renderedBySteps {
			delete(options, jobspec.RenderOption)
		}
		in.warnings = append(in.warnings, warnings...)
		if len(options) > 0 {
			in.providers[name] = jobspec.ProviderSettings{Options: options}
		}
	}
	return in, nil
}

func alwaysRenders(steps []jobspec.Step, name string) bool {
	return !slices.ContainsFunc(steps, func(s jobspec.Step) bool { return s.Provider == name && !s.Render })
}

func checkStepTemplate(providers *providerator.Providerator, name string, opts map[string]string) (*provider.ResolvedTemplate, *cliError) {
	manifests, err := providers.Load()
	if err != nil {
		return nil, newCLIError(exitcode.Fatal, "%v", err)
	}
	m, ok := providerator.Lookup(manifests, name)
	if !ok {
		return nil, newCLIError(exitcode.UsageError, "unknown provider %q", name)
	}
	rt, err := provider.ResolveTemplate(m, "")
	if err != nil {
		return nil, newCLIError(exitcode.UsageError, "%s can't be a step in --ladder: a step uses the provider's default template, and it has none", name)
	}
	if rt.Input == provider.InputQuery {
		return nil, newCLIError(exitcode.UsageError, "%s can't be a step in --ladder: a step uses the provider's default template, and it takes a query", name)
	}
	if opt, unknown := findUnknownOption(rt.Options, opts); unknown {
		if rt.Name == "" {
			return nil, newCLIError(exitcode.UsageError, "%s has no option %q", name, opt)
		}
		return nil, newCLIError(exitcode.UsageError, "%s template %q has no option %q; a step in --ladder always uses this template", name, rt.Name, opt)
	}
	return rt, nil
}

func splitOptions(opts, names []string) (map[string][]string, *cliError) {
	out := map[string][]string{}
	for _, opt := range opts {
		name, rest, ok := strings.Cut(opt, ".")
		switch {
		case ok && slices.Contains(names, name):
			out[name] = append(out[name], rest)
		case len(names) == 1:
			out[names[0]] = append(out[names[0]], opt)
		case ok && !strings.Contains(name, "="):
			return nil, newCLIError(exitcode.UsageError, "--opt %s: %q isn't a provider in --ladder (%s)", opt, name, strings.Join(names, ", "))
		default:
			return nil, newCLIError(exitcode.UsageError, "--opt %s doesn't say which provider it's for (%s); use e.g. --opt %s.%s",
				opt, strings.Join(names, ", "), names[0], opt)
		}
	}
	return out, nil
}
