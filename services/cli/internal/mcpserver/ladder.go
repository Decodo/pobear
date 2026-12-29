package mcpserver

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"

	"github.com/Decodo/pobear/pkg/jobspec"
	"github.com/Decodo/pobear/services/cli/internal/command"
)

type LadderInput struct {
	Climb bool
	Steps []string
}

func (l *LadderInput) UnmarshalJSON(data []byte) error {
	*l = LadderInput{}
	if strings.HasPrefix(strings.TrimSpace(string(data)), "[") {
		return json.Unmarshal(data, &l.Steps)
	}
	return json.Unmarshal(data, &l.Climb)
}

func (l LadderInput) MarshalJSON() ([]byte, error) {
	if len(l.Steps) > 0 {
		return json.Marshal(l.Steps)
	}
	return json.Marshal(l.Climb)
}

type ProviderInput struct {
	Options map[string]string `json:"options,omitempty" jsonschema:"options for this provider, e.g. geo"`
}

func inputSchema[T any]() *jsonschema.Schema {
	schema, err := jsonschema.For[T](&jsonschema.ForOptions{TypeSchemas: map[reflect.Type]*jsonschema.Schema{
		reflect.TypeFor[LadderInput](): {AnyOf: []*jsonschema.Schema{
			{Type: "boolean"},
			{Type: "array", Items: &jsonschema.Schema{Type: "string"}},
		}},
	}})
	if err != nil {
		panic(err)
	}
	return schema
}

func (in FetchInput) ladder(p *command.JobParams) error {
	if in.Ladder.Steps != nil && len(in.Ladder.Steps) == 0 {
		return errors.New(`ladder must be true, false or a list with at least one step, e.g. ["local", "local+chrome"]`)
	}
	p.Ladder = in.Ladder.Climb
	var names []string
	for _, s := range in.Ladder.Steps {
		step, err := jobspec.ParseStep(strings.TrimSpace(s))
		if err != nil {
			return fmt.Errorf("ladder: %w", err)
		}
		p.Steps = append(p.Steps, step)
		name := step.Provider
		if step.Route == "provider" && name == "" {
			name = in.Provider
		}
		if name != "" && !slices.Contains(names, name) {
			names = append(names, name)
		}
	}

	single := in.Geo != "" || len(in.Options) > 0
	switch {
	case len(in.Providers) == 0 && len(names) > 1 && single:
		return fmt.Errorf(`geo and options don't say which provider they're for (%s); use providers, e.g. {%q: {"options": {"geo": "us"}}}`,
			strings.Join(names, ", "), names[0])
	case len(in.Providers) == 0:
		return nil
	case len(p.Steps) == 0:
		return errors.New(`providers needs a list of steps in ladder, e.g. ["local", "provider+decodo"]; without one, use provider, template and options`)
	case single:
		return errors.New("providers can't be combined with geo or options; set them for each provider in providers")
	}

	for _, name := range slices.Sorted(maps.Keys(in.Providers)) {
		if !slices.Contains(names, name) {
			return fmt.Errorf("providers: %q isn't used by any step in ladder", name)
		}
		opts, err := pairs("options", in.Providers[name].Options, "=", "=")
		if err != nil {
			return fmt.Errorf("providers: %s: %w", name, err)
		}
		for _, opt := range opts {
			p.Opts = append(p.Opts, name+"."+opt)
		}
	}
	return nil
}
