package providerator

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/Decodo/pobear/pkg/provider"
	"github.com/Decodo/pobear/providers"
)

type Providerator struct {
	Dir string
}

func New(dir string) *Providerator {
	return &Providerator{Dir: dir}
}

func (p *Providerator) Load() ([]*provider.Manifest, error) {
	return provider.LoadMerged(providers.FS, p.Dir)
}

func Lookup(manifests []*provider.Manifest, name string) (*provider.Manifest, bool) {
	for _, m := range manifests {
		if m.Name == name {
			return m, true
		}
	}
	return nil, false
}

func ResolveTemplate(m *provider.Manifest, templateName string) ([]provider.Option, error) {
	rt, err := provider.ResolveTemplate(m, templateName)
	if err != nil {
		return nil, wrapTemplateSelectionError(err)
	}
	return rt.Options, nil
}

func wrapTemplateSelectionError(err error) error {
	switch e := err.(type) {
	case *provider.ErrTemplateNotFound:
		return fmt.Errorf("%s has no template %q", e.Manifest, e.Name)
	case *provider.ErrTemplateAmbiguous:
		return fmt.Errorf("%s has more than one template and none is marked default; --template is required", e.Manifest)
	default:
		return err
	}
}

func ValidateOptions(providerName string, declared []provider.Option, opts map[string]string) (map[string]any, error) {
	byName := make(map[string]provider.Option, len(declared))
	for _, o := range declared {
		byName[o.Name] = o
	}

	result := make(map[string]any, len(opts))
	for _, name := range slices.Sorted(maps.Keys(opts)) {
		raw := opts[name]
		opt, ok := byName[name]
		if !ok {
			return nil, fmt.Errorf("%s has no option %q", providerName, name)
		}
		v, err := coerceOption(providerName, opt, raw)
		if err != nil {
			return nil, err
		}
		result[name] = v
	}
	return result, nil
}

func coerceOption(providerName string, opt provider.Option, raw string) (any, error) {
	switch opt.Type {
	case "bool":
		b, err := strconv.ParseBool(raw)
		if err != nil {
			return nil, fmt.Errorf("%s option %q must be a bool, got %q", providerName, opt.Name, raw)
		}
		return b, nil
	case "int":
		n, err := strconv.Atoi(raw)
		if err != nil {
			return nil, fmt.Errorf("%s option %q must be an int, got %q", providerName, opt.Name, raw)
		}
		if opt.Min != nil && n < *opt.Min {
			return nil, fmt.Errorf("%s option %q must be >= %d, got %d", providerName, opt.Name, *opt.Min, n)
		}
		if opt.Max != nil && n > *opt.Max {
			return nil, fmt.Errorf("%s option %q must be <= %d, got %d", providerName, opt.Name, *opt.Max, n)
		}
		return n, nil
	case "enum":
		if !slices.Contains(opt.Values, raw) {
			return nil, fmt.Errorf("%s option %q must be one of %s, got %q", providerName, opt.Name, strings.Join(opt.Values, ", "), raw)
		}
		return raw, nil
	case "string":
		if opt.Pattern != "" {
			matched, err := regexp.MatchString(opt.Pattern, raw)
			if err != nil {
				return nil, err
			}
			if !matched {
				return nil, fmt.Errorf("%s option %q must match pattern %q, got %q", providerName, opt.Name, opt.Pattern, raw)
			}
		}
		return raw, nil
	default:
		return raw, nil
	}
}

type SchemaOption struct {
	Name        string   `json:"name"`
	Type        string   `json:"type"`
	Pattern     string   `json:"pattern,omitempty"`
	Min         *int     `json:"min,omitempty"`
	Max         *int     `json:"max,omitempty"`
	Values      []string `json:"values,omitempty"`
	Default     any      `json:"default,omitempty"`
	WarnIfUnset bool     `json:"warnIfUnset,omitempty"`
}

type SchemaTemplate struct {
	Name    string         `json:"name"`
	Default bool           `json:"default,omitempty"`
	Input   string         `json:"input"`
	Options []SchemaOption `json:"options"`
}

type Schema struct {
	Name      string           `json:"name"`
	Input     string           `json:"input,omitempty"`
	Templates []SchemaTemplate `json:"templates,omitempty"`
	Options   []SchemaOption   `json:"options,omitempty"`
}

func BuildSchema(m *provider.Manifest) Schema {
	s := Schema{Name: m.Name}
	if len(m.Templates) > 0 {
		s.Templates = make([]SchemaTemplate, len(m.Templates))
		for i, t := range m.Templates {
			s.Templates[i] = SchemaTemplate{Name: t.Name, Default: t.Default, Input: provider.ResolvedInput(t.Input), Options: buildSchemaOptions(t.Options)}
		}
		return s
	}
	s.Input = provider.ResolvedInput(m.Input)
	s.Options = buildSchemaOptions(m.Options)
	return s
}

func buildSchemaOptions(opts []provider.Option) []SchemaOption {
	out := make([]SchemaOption, len(opts))
	for i, o := range opts {
		out[i] = SchemaOption{
			Name:        o.Name,
			Type:        o.Type,
			Default:     o.Default,
			Pattern:     o.Pattern,
			Min:         o.Min,
			Max:         o.Max,
			Values:      o.Values,
			WarnIfUnset: o.WarnIfUnset,
		}
	}
	return out
}
