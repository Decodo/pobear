package core

import (
	"fmt"
	"maps"
	"slices"

	"github.com/Decodo/pobear/pkg/credentials"
	"github.com/Decodo/pobear/pkg/jobspec"
	"github.com/Decodo/pobear/pkg/provider"
	"github.com/Decodo/pobear/pkg/utils"
)

type missingCredentialError struct{ provider string }

func (e *missingCredentialError) Error() string {
	return fmt.Sprintf("missing credential for provider %q (run: pobear auth %s)", e.provider, e.provider)
}

func (e *liveExecutor) checkProviders(manifests manifestLookup, spec *jobspec.Spec) error {
	if len(spec.Fetch.Ladder.Steps) == 0 {
		if verr := checkTemplateInput(manifests, spec); verr != nil {
			return verr
		}
		return nil
	}

	for i, step := range spec.Fetch.Steps() {
		if step.Route != "provider" {
			continue
		}
		m, verr := checkProviderStep(manifests, spec, i, step)
		if verr != nil {
			return verr
		}
		_, ok, err := credentials.Load(e.paths.Credentials, m.Name, m.Auth.Credential)
		if err != nil {
			return err
		}
		if !ok {
			return &missingCredentialError{provider: m.Name}
		}
	}
	return nil
}

func checkProviderStep(manifests manifestLookup, spec *jobspec.Spec, i int, step jobspec.Step) (*provider.Manifest, *jobspec.ValidationError) {
	m, ok := manifests.Lookup(step.Provider)
	if !ok {
		return nil, jobspec.StepErrorf(i, "step %q: unknown provider %q", step, step.Provider)
	}
	cfg := spec.Fetch.ForStep(step)
	rt, err := provider.ResolveTemplate(m, cfg.Template)
	if err != nil {
		return nil, jobspec.StepErrorf(i, "step %q: %v", step, err)
	}
	if source, want := sourceInput(spec.Source); rt.Input != want {
		return nil, jobspec.StepErrorf(i, "step %q takes `%s`, but `%s` needs a provider template whose `input` is `%s`", step, rt.Input, source, want)
	}
	canRender := slices.ContainsFunc(rt.Options, func(o provider.Option) bool {
		return o.Name == jobspec.RenderOption && o.Type == "bool"
	})
	if step.Render && !canRender {
		return nil, jobspec.StepErrorf(i, "step %q: %s has no `%s` option of type `bool`", step, templateLabel(m, rt.Name), jobspec.RenderOption)
	}

	field := "fetch.options"
	if step.Provider != spec.Fetch.Name {
		field = "fetch.providers." + step.Provider + ".options"
	}
	return m, checkOptions(cfg.Options, rt.Options, field, templateLabel(m, rt.Name))
}

func checkOptions(options map[string]any, declared []provider.Option, field, owner string) *jobspec.ValidationError {
	for _, name := range slices.Sorted(maps.Keys(options)) {
		path := field + "." + name
		i := slices.IndexFunc(declared, func(o provider.Option) bool { return o.Name == name })
		if i < 0 {
			return utils.Errorf(path, "`%s`: %s has no such option", path, owner)
		}
		if err := declared[i].CheckValue(options[name]); err != nil {
			return utils.Errorf(path, "`%s` %v", path, err)
		}
	}
	return nil
}

func templateLabel(m *provider.Manifest, template string) string {
	if template == "" {
		return m.Name
	}
	return fmt.Sprintf("%s template `%s`", m.Name, template)
}

func checkTemplateInput(manifests manifestLookup, spec *jobspec.Spec) *jobspec.ValidationError {
	if spec.Fetch.Name == "" {
		return nil
	}
	m, ok := manifests.Lookup(spec.Fetch.Name)
	if !ok {
		return nil
	}
	rt, err := provider.ResolveTemplate(m, spec.Fetch.Template)
	if err != nil {
		return nil
	}

	source, want := sourceInput(spec.Source)
	if rt.Input == want {
		return nil
	}

	field, takes := "fetch.name", m.Name
	if rt.Name != "" {
		field, takes = "fetch.template", fmt.Sprintf("%s template `%s`", m.Name, rt.Name)
	}
	return &jobspec.ValidationError{
		Field:   field,
		Message: fmt.Sprintf("`%s` needs a provider template whose `input` is `%s`; %s takes `%s`", source, want, takes, rt.Input),
	}
}

func sourceInput(s jobspec.Source) (field, input string) {
	switch {
	case len(s.Queries) > 0:
		return "source.queries", provider.InputQuery
	case s.Crawl != nil:
		return "source.crawl", provider.InputURL
	default:
		return "source.urls", provider.InputURL
	}
}
