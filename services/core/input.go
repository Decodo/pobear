package core

import (
	"fmt"

	"github.com/Decodo/pobear/pkg/jobspec"
	"github.com/Decodo/pobear/pkg/provider"
)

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
