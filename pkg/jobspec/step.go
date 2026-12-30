package jobspec

import (
	"fmt"
	"slices"
	"strings"
)

const RenderOption = "render"

type Step struct {
	Route    string
	Browser  string
	Provider string
	Render   bool
}

func ParseStep(s string) (Step, error) {
	parts := strings.Split(s, "+")
	route, rest := parts[0], parts[1:]

	switch route {
	case "local", "proxy", "provider":
	default:
		return Step{}, fmt.Errorf("step %q must start with local, proxy or provider", s)
	}
	if slices.Contains(rest, "") {
		return Step{}, fmt.Errorf("step %q has nothing after a `+`", s)
	}

	step := Step{Route: route}
	if route != "provider" {
		if len(rest) > 1 {
			return Step{}, fmt.Errorf("step %q can have only a browser after %s, e.g. %s+chrome", s, route, route)
		}
		if len(rest) == 1 {
			step.Browser = rest[0]
		}
		return step, nil
	}

	if n := len(rest); n > 0 && rest[n-1] == RenderOption {
		step.Render = true
		rest = rest[:n-1]
	}
	if len(rest) > 1 {
		return Step{}, fmt.Errorf("step %q can have only a provider name and render after provider, e.g. provider+decodo+render", s)
	}
	if len(rest) == 1 {
		step.Provider = rest[0]
	}
	return step, nil
}

func (s Step) MarshalText() ([]byte, error) { return []byte(s.String()), nil }

func (s *Step) UnmarshalText(text []byte) error {
	step, err := ParseStep(string(text))
	if err != nil {
		return err
	}
	*s = step
	return nil
}

func (s Step) String() string {
	parts := []string{s.Route}
	if s.Browser != "" {
		parts = append(parts, s.Browser)
	}
	if s.Provider != "" {
		parts = append(parts, s.Provider)
	}
	if s.Render {
		parts = append(parts, RenderOption)
	}
	return strings.Join(parts, "+")
}
