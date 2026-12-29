package jobspec_test

import (
	"reflect"
	"testing"

	"github.com/Decodo/pobear/pkg/jobspec"
)

func TestFetchSteps(t *testing.T) {
	climb := jobspec.Ladder{Climb: true}
	tests := []struct {
		name  string
		fetch jobspec.Fetch
		want  []string
	}{
		{"one tier", jobspec.Fetch{Use: "proxy", Proxy: "http://p.test"}, []string{"proxy"}},
		{"one browser", jobspec.Fetch{Use: "local", Browser: "chrome"}, []string{"local+chrome"}},
		{"one provider", jobspec.Fetch{Use: "provider", Name: "acme"}, []string{"provider+acme"}},
		{"ladder: true, all tiers", jobspec.Fetch{Use: "local", Ladder: climb, Proxy: "http://p.test", Name: "acme"}, []string{"local", "proxy", "provider+acme"}},
		{"ladder: true skips what isn't set", jobspec.Fetch{Use: "local", Ladder: climb, Name: "acme"}, []string{"local", "provider+acme"}},
		{"ladder: true starts at use", jobspec.Fetch{Use: "proxy", Ladder: climb, Name: "acme"}, []string{"proxy", "provider+acme"}},
		{"ladder: true with nothing above", jobspec.Fetch{Use: "local", Ladder: climb}, []string{"local"}},
		{
			"a list keeps its order and names the provider",
			jobspec.Fetch{Name: "acme", Ladder: jobspec.Ladder{Steps: []jobspec.Step{{Route: "provider", Render: true}, {Route: "local"}}}},
			[]string{"provider+acme+render", "local"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got []string
			for _, step := range tt.fetch.Steps() {
				got = append(got, step.String())
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Steps() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestFetchForStep(t *testing.T) {
	single := jobspec.Fetch{Proxy: "http://p.test", Name: "acme", Template: "product", Options: map[string]any{"geo": "us"}}
	several := jobspec.Fetch{Providers: map[string]jobspec.ProviderSettings{
		"acme": {Options: map[string]any{"geo": "us"}},
		"beta": {Options: map[string]any{"render": false}},
	}}
	type settings struct {
		browser, proxy, name, template string
		options                        map[string]any
	}
	tests := []struct {
		name  string
		fetch jobspec.Fetch
		step  jobspec.Step
		want  settings
	}{
		{"local never gets the proxy", single, jobspec.Step{Route: "local", Browser: "chrome"}, settings{browser: "chrome", name: "acme", template: "product", options: single.Options}},
		{"proxy", single, jobspec.Step{Route: "proxy"}, settings{proxy: "http://p.test", name: "acme", template: "product", options: single.Options}},
		{"the single provider", single, jobspec.Step{Route: "provider", Provider: "acme"}, settings{name: "acme", template: "product", options: single.Options}},
		{"render adds to the options", single, jobspec.Step{Route: "provider", Provider: "acme", Render: true}, settings{name: "acme", template: "product", options: map[string]any{"geo": "us", "render": true}}},
		{"another provider gets no settings", single, jobspec.Step{Route: "provider", Provider: "beta"}, settings{name: "beta"}},
		{"one of several", several, jobspec.Step{Route: "provider", Provider: "acme"}, settings{name: "acme", options: map[string]any{"geo": "us"}}},
		{"render wins over the option", several, jobspec.Step{Route: "provider", Provider: "beta", Render: true}, settings{name: "beta", options: map[string]any{"render": true}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := tt.fetch.ForStep(tt.step)
			got := settings{f.Browser, f.Proxy, f.Name, f.Template, f.Options}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("ForStep() = %+v, want %+v", got, tt.want)
			}
		})
	}
	if _, changed := single.Options["render"]; changed {
		t.Error("ForStep changed the job's own options")
	}
}
