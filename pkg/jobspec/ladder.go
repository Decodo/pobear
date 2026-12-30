package jobspec

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"

	"gopkg.in/yaml.v3"

	"github.com/Decodo/pobear/pkg/utils"
)

type Ladder struct {
	Climb bool
	Steps []Step
}

type ProviderSettings struct {
	Options map[string]any `yaml:"options,omitempty" json:"options,omitempty"`
}

func (l Ladder) value() any {
	if len(l.Steps) > 0 {
		return l.Steps
	}
	return l.Climb
}

func (l Ladder) MarshalYAML() (any, error) { return l.value(), nil }

func (l Ladder) MarshalJSON() ([]byte, error) { return json.Marshal(l.value()) }

func (l *Ladder) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind == yaml.SequenceNode {
		return node.Decode(&l.Steps)
	}
	return node.Decode(&l.Climb)
}

func parseLadderSwitch(m map[string]any) (bool, *ValidationError) {
	raw, ok := m["ladder"]
	if !ok {
		return false, nil
	}
	climb, ok := raw.(bool)
	if !ok {
		return false, utils.Errorf("fetch.ladder", "`fetch.ladder` must be `true`, `false` or a list of steps, got %v", raw)
	}
	return climb, nil
}

const defaultTemplateOnly = "a provider step uses the provider's default template"

func parseFetchSteps(m map[string]any, list []any, fetch *Fetch) *ValidationError {
	if _, ok := m["use"]; ok {
		return utils.Errorf("fetch.use", "`fetch.use` can't be combined with a list of steps in `fetch.ladder`; the steps say how to fetch")
	}
	if _, ok := m["template"]; ok {
		return utils.Errorf("fetch.template", "`fetch.template` can't be combined with a list of steps in `fetch.ladder`; %s", defaultTemplateOnly)
	}
	if _, ok := m["browser"]; ok {
		return utils.Errorf("fetch.browser", "`fetch.browser` can't be combined with a list of steps in `fetch.ladder`; name the browser in a step, e.g. `local+chrome`")
	}

	steps, err := parseSteps(list)
	if err != nil {
		return err
	}
	fetch.Ladder.Steps = steps

	if err := parseStepsProxy(m, fetch); err != nil {
		return err
	}
	if err := parseStepsProfile(m, fetch); err != nil {
		return err
	}
	if err := parseStepsProviders(m, fetch); err != nil {
		return err
	}
	return checkRepeatedSteps(*fetch)
}

func parseSteps(list []any) ([]Step, *ValidationError) {
	if len(list) == 0 {
		return nil, utils.Errorf("fetch.ladder", "`fetch.ladder` must have at least one step, e.g. `local`")
	}
	steps := make([]Step, len(list))
	for i, item := range list {
		s, ok := item.(string)
		if !ok {
			return nil, StepErrorf(i, "a step must be text, e.g. `local`, got %v", item)
		}
		step, err := ParseStep(s)
		if err != nil {
			return nil, StepErrorf(i, "%v", err)
		}
		steps[i] = step
	}
	return steps, nil
}

func parseStepsProxy(m map[string]any, fetch *Fetch) *ValidationError {
	first := slices.IndexFunc(fetch.Ladder.Steps, func(s Step) bool { return s.Route == "proxy" })
	proxy, set, err := nonEmptyString(m, "proxy", "fetch.proxy")
	switch {
	case err != nil:
		return err
	case first >= 0 && !set:
		return StepErrorf(first, "step %q needs `fetch.proxy`", fetch.Ladder.Steps[first])
	case first < 0 && set:
		return unusedByStepsError("fetch.proxy")
	}
	fetch.Proxy = proxy
	return nil
}

func parseStepsProfile(m map[string]any, fetch *Fetch) *ValidationError {
	plain := slices.ContainsFunc(fetch.Ladder.Steps, func(s Step) bool { return s.Route != "provider" && s.Browser == "" })
	_, set := m["profile"]
	if set && !plain {
		return utils.Errorf("fetch.profile", "`fetch.profile` isn't used by any step in `fetch.ladder`: it's for `local` and `proxy` without a browser")
	}
	if !plain {
		return nil
	}
	fetch.Profile = "chrome"
	if !set {
		return nil
	}
	fetch.Profile = utils.GetString(m, "profile", "")
	return utils.EnumField("fetch.profile", fetch.Profile, "chrome", "firefox", "safari")
}

func parseStepsProviders(m map[string]any, fetch *Fetch) *ValidationError {
	name, named, err := nonEmptyString(m, "name", "fetch.name")
	if err != nil {
		return err
	}
	fetch.Name = name

	_, several := m["providers"]
	for _, key := range []string{"name", "options"} {
		field := "fetch." + key
		if _, set := m[key]; !set {
			continue
		}
		if several {
			return utils.Errorf(field, "`%s` can't be combined with `fetch.providers`; set each provider's `options` there", field)
		}
		if !named {
			return utils.Errorf(field, "`%s` needs `fetch.name`, or set it for each provider in `fetch.providers`", field)
		}
	}

	used := map[string]bool{}
	for i, step := range fetch.Ladder.Steps {
		if step.Route != "provider" {
			continue
		}
		if step.Provider == "" && !named {
			return StepErrorf(i, "step %q needs `fetch.name`, or a provider's name in the step, e.g. `provider+decodo`", step)
		}
		used[fetch.resolveStep(step).Provider] = true
	}
	if named && !used[name] {
		return unusedByStepsError("fetch.name")
	}

	if fetch.Options, err = parseStepOptions(m, "fetch.options"); err != nil {
		return err
	}
	if !several {
		return nil
	}
	fetch.Providers, err = parseProviderMap(m["providers"], used)
	return err
}

func parseProviderMap(raw any, used map[string]bool) (map[string]ProviderSettings, *ValidationError) {
	entries, ok := raw.(map[string]any)
	if !ok {
		return nil, utils.Errorf("fetch.providers", "`fetch.providers` must be a mapping")
	}
	providers := make(map[string]ProviderSettings, len(entries))
	for _, name := range slices.Sorted(maps.Keys(entries)) {
		field := "fetch.providers." + name
		if !used[name] {
			return nil, unusedByStepsError(field)
		}
		entry, err := utils.AsMapping(entries[name], field, "template", "options")
		if err != nil {
			return nil, err
		}
		if _, ok := entry["template"]; ok {
			return nil, utils.Errorf(field+".template", "`%s.template` isn't supported; %s", field, defaultTemplateOnly)
		}
		options, err := parseStepOptions(entry, field+".options")
		if err != nil {
			return nil, err
		}
		providers[name] = ProviderSettings{Options: options}
	}
	return providers, nil
}

func parseStepOptions(m map[string]any, field string) (map[string]any, *ValidationError) {
	raw, ok := m["options"]
	if !ok {
		return nil, nil
	}
	options, ok := raw.(map[string]any)
	if !ok {
		return nil, utils.Errorf(field, "`%s` must be a mapping", field)
	}
	return options, nil
}

func checkRepeatedSteps(fetch Fetch) *ValidationError {
	seen := make(map[Step]int, len(fetch.Ladder.Steps))
	for i, step := range fetch.Ladder.Steps {
		resolved := fetch.resolveStep(step)
		if first, ok := seen[resolved]; ok {
			return StepErrorf(i, "step %q is the same as step %d, %q", step, first+1, fetch.Ladder.Steps[first])
		}
		seen[resolved] = i
	}
	return nil
}

func (f Fetch) resolveStep(step Step) Step {
	if step.Route == "provider" && step.Provider == "" {
		step.Provider = f.Name
	}
	return step
}

func (l Ladder) hasBrowser() bool {
	return slices.ContainsFunc(l.Steps, func(s Step) bool { return s.Browser != "" })
}

func nonEmptyString(m map[string]any, key, field string) (value string, set bool, err *ValidationError) {
	raw, ok := m[key]
	if !ok {
		return "", false, nil
	}
	s, ok := raw.(string)
	if !ok || s == "" {
		return "", false, utils.Errorf(field, "`%s` must be non-empty text, got %#v", field, raw)
	}
	return s, true, nil
}

func StepErrorf(i int, format string, args ...any) *ValidationError {
	field := fmt.Sprintf("fetch.ladder[%d]", i)
	return utils.Errorf(field, "`%s`: %s", field, fmt.Sprintf(format, args...))
}

func unusedByStepsError(field string) *ValidationError {
	return utils.Errorf(field, "`%s` isn't used by any step in `fetch.ladder`", field)
}

func (f Fetch) Steps() []Step {
	if len(f.Ladder.Steps) > 0 {
		steps := make([]Step, len(f.Ladder.Steps))
		for i, step := range f.Ladder.Steps {
			steps[i] = f.resolveStep(step)
		}
		return steps
	}

	first := f.resolveStep(Step{Route: f.Use, Browser: f.Browser})
	steps := []Step{first}
	start := slices.Index(FetchTierOrder, f.Use)
	if !f.Ladder.Climb || start < 0 {
		return steps
	}
	for _, route := range FetchTierOrder[start+1:] {
		if (route == "proxy" && f.Proxy != "") || (route == "provider" && f.Name != "") {
			steps = append(steps, f.resolveStep(Step{Route: route}))
		}
	}
	return steps
}

func (f Fetch) ForStep(step Step) Fetch {
	f.Browser = step.Browser
	if step.Route != "proxy" {
		f.Proxy = ""
	}
	if step.Route != "provider" {
		return f
	}
	if step.Provider != f.Name {
		f.Name, f.Template, f.Options = step.Provider, "", f.Providers[step.Provider].Options
	}
	if step.Render {
		options := map[string]any{}
		maps.Copy(options, f.Options)
		options[RenderOption] = true
		f.Options = options
	}
	return f
}
