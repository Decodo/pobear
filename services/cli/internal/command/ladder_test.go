package command

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Decodo/pobear/pkg/jobspec"
	"github.com/Decodo/pobear/services/cli/internal/providerator"
)

func TestLadderFlag(t *testing.T) {
	tests := []struct{ value, want, wantErr string }{
		{value: "true", want: "true"},
		{value: "false", want: "false"},
		{value: "local", want: "local"},
		{value: "local, local+chrome ,provider+acme+render", want: "local,local+chrome,provider+acme+render"},
		{value: "", wantErr: `step "" must start with`},
		{value: "local,,proxy", wantErr: `step "" must start with`},
		{value: "local,headless", wantErr: `step "headless" must start with`},
	}
	for _, tt := range tests {
		t.Run(tt.value, func(t *testing.T) {
			f := ladderFlag{climb: true}
			err := f.Set(tt.value)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Errorf("error %v, want %q", err, tt.wantErr)
				}
				return
			}
			if err != nil || f.String() != tt.want {
				t.Errorf("Set(%q) = %q, %v; want %q", tt.value, f.String(), err, tt.want)
			}
		})
	}
}

func TestLadderWithoutEquals(t *testing.T) {
	tests := []struct {
		args []string
		want string
	}{
		{args: []string{"https://a.test"}},
		{args: []string{"urls.txt"}},
		{args: []string{"local", "https://a.test"}, want: "--ladder=local"},
		{args: []string{"local,", "proxy", "https://a.test"}, want: "--ladder=local,proxy"},
		{args: []string{"local, local+chrome", "https://a.test"}, want: "--ladder=local,local+chrome"},
		{args: []string{",local", "https://a.test"}, want: "--ladder=local"},
	}
	for _, tt := range tests {
		t.Run(strings.Join(tt.args, " "), func(t *testing.T) {
			err := (&ladderFlag{climb: true}).checkArgs(tt.args)
			if (err == nil) != (tt.want == "") || (err != nil && !strings.HasSuffix(err.Error(), ": "+tt.want)) {
				t.Errorf("checkArgs() = %v, want %q", err, tt.want)
			}
		})
	}
}

func stepProviders(t *testing.T) *providerator.Providerator {
	t.Helper()
	dir := t.TempDir()
	for name, renderWarns := range map[string]string{"acme": "", "beta": "", "warny": ", warnIfUnset: true"} {
		manifest := strings.Replace(`name: NAME
endpoint: http://127.0.0.1:1/api
auth: {type: bearer, credential: token}
templates:
  - name: page
    default: true
    options: [{name: render, type: boolWARN}, {name: geo, type: string, default: us, warnIfUnset: true}]
    request: {body: {url: "{{ .URL }}", render: "{{ .Options.render }}", geo: "{{ .Options.geo }}"}}
  - name: product
    options: [{name: size, type: int}]
    request: {body: {url: "{{ .URL }}"}}
response: {body: "$.content"}
`, "NAME", name, 1)
		manifest = strings.Replace(manifest, "WARN", renderWarns, 1)
		if err := os.WriteFile(filepath.Join(dir, name+".yaml"), []byte(manifest), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for name, templates := range map[string]string{
		"choosy": `[{name: a, request: {body: {url: "{{ .URL }}"}}}, {name: b, request: {body: {url: "{{ .URL }}"}}}]`,
		"finder": `[{name: search, input: query, request: {body: {q: "{{ .Query }}"}}}]`,
	} {
		manifest := "name: " + name + "\nendpoint: http://127.0.0.1:1/api\nauth: {type: bearer, credential: token}\ntemplates: " + templates + "\nresponse: {body: \"$.content\"}\n"
		if err := os.WriteFile(filepath.Join(dir, name+".yaml"), []byte(manifest), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return providerator.New(dir)
}

func stepList(t *testing.T, value string) []jobspec.Step {
	t.Helper()
	var f ladderFlag
	if err := f.Set(value); err != nil {
		t.Fatal(err)
	}
	return f.steps
}

func TestResolveSteps(t *testing.T) {
	type settings = map[string]jobspec.ProviderSettings
	tests := []struct {
		name          string
		steps         string
		params        JobParams
		wantSteps     string
		wantProviders settings
		wantWarnings  []string
	}{
		{name: "no provider", steps: "local,local+chrome", wantSteps: "local,local+chrome"},
		{
			name: "--provider names the plain step", steps: "local,provider+render", params: JobParams{Provider: "acme", Geo: "de"},
			wantSteps: "local,provider+acme+render", wantProviders: settings{"acme": {Options: map[string]any{"geo": "de"}}},
		},
		{
			name: "one provider needs no prefix", steps: "provider+acme", params: JobParams{Opts: []string{"geo=de"}},
			wantSteps: "provider+acme", wantProviders: settings{"acme": {Options: map[string]any{"geo": "de"}}},
		},
		{
			name: "one provider may have a prefix", steps: "provider+acme", params: JobParams{Opts: []string{"acme.geo=de"}},
			wantSteps: "provider+acme", wantProviders: settings{"acme": {Options: map[string]any{"geo": "de"}}},
		},
		{
			name: "several providers", steps: "provider+acme,local,provider+beta,provider+beta+render",
			params:    JobParams{Opts: []string{"acme.geo=fr", "beta.geo=de"}},
			wantSteps: "provider+acme,local,provider+beta,provider+beta+render",
			wantProviders: settings{
				"acme": {Options: map[string]any{"geo": "fr"}},
				"beta": {Options: map[string]any{"geo": "de"}},
			},
		},
		{
			name: "no warning about render when every step sets it", steps: "provider+warny+render", params: JobParams{Geo: "de"},
			wantSteps: "provider+warny+render", wantProviders: settings{"warny": {Options: map[string]any{"geo": "de"}}},
		},
		{
			name: "render steps without any options", steps: "provider+warny+render",
			wantSteps:    "provider+warny+render",
			wantWarnings: []string{`pobear: warning: no geo set for warny (template page), using "us"; pass --opt geo=<value> to choose`},
		},
		{
			name: "warning about render when a step leaves it out", steps: "provider+warny,provider+warny+render", params: JobParams{Geo: "de"},
			wantSteps: "provider+warny,provider+warny+render", wantProviders: settings{"warny": {Options: map[string]any{"geo": "de"}}},
			wantWarnings: []string{"pobear: warning: no render set for warny (template page); pass --opt render=<value> to choose"},
		},
		{
			name: "warnings name the provider", steps: "provider+acme,provider+beta", params: JobParams{Opts: []string{"acme.geo=de"}},
			wantSteps: "provider+acme,provider+beta", wantProviders: settings{"acme": {Options: map[string]any{"geo": "de"}}},
			wantWarnings: []string{`pobear: warning: no geo set for beta (template page), using "us"; pass --opt beta.geo=<value> to choose`},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.params.Steps = stepList(t, tt.steps)
			got, cerr := resolveSteps(tt.params, stepProviders(t), "", scrapeURLs, false)
			if cerr != nil {
				t.Fatal(cerr)
			}
			if steps := (&ladderFlag{steps: got.steps}).String(); steps != tt.wantSteps {
				t.Errorf("steps %s, want %s", steps, tt.wantSteps)
			}
			if len(got.providers)+len(tt.wantProviders) > 0 && !reflect.DeepEqual(got.providers, tt.wantProviders) {
				t.Errorf("providers %+v, want %+v", got.providers, tt.wantProviders)
			}
			if !reflect.DeepEqual(got.warnings, tt.wantWarnings) {
				t.Errorf("warnings %q, want %q", got.warnings, tt.wantWarnings)
			}
		})
	}
}

func TestResolveStepsErrors(t *testing.T) {
	tests := []struct {
		name    string
		steps   string
		params  JobParams
		wantMsg string
	}{
		{"browser flag", "local", JobParams{Browser: "chrome"}, "--browser can't be combined with steps in --ladder: name the browser in a step"},
		{"render flag", "local", JobParams{Render: true}, "--render can't be combined with steps in --ladder"},
		{"plain provider step without --provider", "local,provider", JobParams{}, `step "provider" in --ladder needs --provider`},
		{"unused --provider", "local,provider+acme", JobParams{Provider: "beta"}, "--provider isn't used by any step in --ladder; add the step provider+beta"},
		{"option without a provider step", "local", JobParams{Opts: []string{"geo=us"}}, "--opt needs a provider step in --ladder"},
		{"unknown provider", "provider+nope", JobParams{}, `unknown provider "nope"`},
		{"option without a prefix", "provider+acme,provider+beta", JobParams{Opts: []string{"geo=us"}}, "--opt geo=us doesn't say which provider it's for (acme, beta); use e.g. --opt acme.geo=us"},
		{"option of an unused provider", "provider+acme,provider+beta", JobParams{Opts: []string{"gamma.geo=us"}}, `--opt gamma.geo=us: "gamma" isn't a provider in --ladder (acme, beta)`},
		{"provider named render", "provider", JobParams{Provider: "render"}, `a provider named "render" can't be used by the step "provider" in --ladder`},
		{"template", "local,provider+acme", JobParams{Template: "product"}, "--template can't be combined with steps in --ladder: a provider step uses the provider's default template"},
		{"no default template", "provider+choosy", JobParams{}, "choosy can't be a step in --ladder: a step uses the provider's default template, and it has none"},
		{"default template takes a query", "provider+finder", JobParams{}, "finder can't be a step in --ladder: a step uses the provider's default template, and it takes a query"},
		{"option of another template", "provider+acme", JobParams{Opts: []string{"size=1"}}, `acme template "page" has no option "size"; a step in --ladder always uses this template`},
		{"geo for several providers", "provider+acme,provider+beta", JobParams{Geo: "us"}, "--geo doesn't say which provider it's for (acme, beta); use e.g. --opt acme.geo=us"},
		{"unknown option", "provider+acme,provider+beta", JobParams{Opts: []string{"beta.nope=1"}}, `beta template "page" has no option "nope"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.params.Steps = stepList(t, tt.steps)
			_, cerr := resolveSteps(tt.params, stepProviders(t), "", scrapeURLs, false)
			if cerr == nil || !strings.Contains(cerr.message, tt.wantMsg) {
				t.Errorf("error %v, want %q", cerr, tt.wantMsg)
			}
		})
	}
}
