package mcpserver_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Decodo/pobear/pkg/jobresult"
	"github.com/Decodo/pobear/pkg/jobspec"
	"github.com/Decodo/pobear/services/cli/internal/command"
	"github.com/Decodo/pobear/services/cli/internal/mcpserver"
	"github.com/Decodo/pobear/services/cli/internal/providerator"
)

func ladderServer(t *testing.T, runner *fakeRunner) *mcp.ClientSession {
	t.Helper()
	dir := t.TempDir()
	for _, name := range []string{"acme", "beta"} {
		manifest := strings.Replace(`name: NAME
endpoint: http://127.0.0.1:1/api
auth: {type: bearer, credential: token}
options: [{name: geo, type: string, default: us, warnIfUnset: true}]
request: {body: {url: "{{ .URL }}", geo: "{{ .Options.geo }}"}}
response: {body: "$.content"}
`, "NAME", name, 1)
		if err := os.WriteFile(filepath.Join(dir, name+".yaml"), []byte(manifest), 0o600); err != nil {
			t.Fatal(err)
		}
		t.Setenv("POBEAR_PROVIDER_"+strings.ToUpper(name)+"_TOKEN", "x")
	}
	return connect(t, mcpserver.NewServer(&command.Jobs{Runner: runner, Providers: providerator.New(dir)}, "dev", nil))
}

func TestLadderInput(t *testing.T) {
	tests := []struct {
		name         string
		args         map[string]any
		want         jobspec.Fetch
		wantWarnings []string
	}{
		{name: "true", args: map[string]any{"ladder": true}, want: jobspec.Fetch{Use: "local", Ladder: jobspec.Ladder{Climb: true}}},
		{name: "false", args: map[string]any{"ladder": false}, want: jobspec.Fetch{Use: "local"}},
		{
			name: "steps", args: map[string]any{"ladder": []string{"local", " local+chrome"}},
			want: jobspec.Fetch{Ladder: jobspec.Ladder{Steps: []jobspec.Step{{Route: "local"}, {Route: "local", Browser: "chrome"}}}},
		},
		{
			name: "one provider", args: map[string]any{"ladder": []string{"local", "provider"}, "provider": "acme", "geo": "de"},
			want: jobspec.Fetch{
				Ladder:    jobspec.Ladder{Steps: []jobspec.Step{{Route: "local"}, {Route: "provider", Provider: "acme"}}},
				Providers: map[string]jobspec.ProviderSettings{"acme": {Options: map[string]any{"geo": "de"}}},
			},
		},
		{
			name: "several providers",
			args: map[string]any{
				"ladder":    []string{"provider+acme", "provider+beta"},
				"providers": map[string]any{"acme": map[string]any{"options": map[string]any{"geo": "de"}}},
			},
			want: jobspec.Fetch{
				Ladder:    jobspec.Ladder{Steps: []jobspec.Step{{Route: "provider", Provider: "acme"}, {Route: "provider", Provider: "beta"}}},
				Providers: map[string]jobspec.ProviderSettings{"acme": {Options: map[string]any{"geo": "de"}}},
			},
			wantWarnings: []string{`pobear: warning: no geo set for beta, using "us"; set providers.beta.options.geo to choose`},
		},
	}
	for _, tt := range tests {
		for _, tool := range []string{"scrape", "crawl"} {
			t.Run(tool+" "+tt.name, func(t *testing.T) {
				runner := &fakeRunner{}
				args := map[string]any{"url": "https://a.test"}
				for k, v := range tt.args {
					args[k] = v
				}
				res, err := ladderServer(t, runner).CallTool(t.Context(), &mcp.CallToolParams{Name: tool, Arguments: args})
				if err != nil {
					t.Fatal(err)
				}
				out := structured[struct{ Warnings []string }](t, res)
				got := jobspec.Fetch{Use: runner.spec.Fetch.Use, Ladder: runner.spec.Fetch.Ladder, Providers: runner.spec.Fetch.Providers}
				if !reflect.DeepEqual(got, tt.want) {
					t.Errorf("fetch = %+v, want %+v", got, tt.want)
				}
				if !reflect.DeepEqual(out.Warnings, tt.wantWarnings) {
					t.Errorf("warnings = %q, want %q", out.Warnings, tt.wantWarnings)
				}
			})
		}
	}
}

func TestLadderSchema(t *testing.T) {
	session := connect(t, mcpserver.NewServer(&command.Jobs{}, "dev", nil))
	res, err := session.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range res.Tools {
		data, err := json.Marshal(tool.InputSchema)
		if err != nil {
			t.Fatal(err)
		}
		var schema struct {
			Properties map[string]struct {
				AnyOf       []map[string]any
				Description string
			}
		}
		if err := json.Unmarshal(data, &schema); err != nil {
			t.Fatal(err)
		}
		ladder := schema.Properties["ladder"]
		if len(ladder.AnyOf) != 2 || ladder.Description == "" {
			t.Errorf("%s ladder schema = %+v, want a boolean or a list, with a description", tool.Name, ladder)
		}
	}
}

func TestStepIsReported(t *testing.T) {
	attempts := []jobresult.Attempt{{Tier: "local", Step: "local", Status: 403}, {Tier: "local", Step: "local+chrome", Status: 403}}
	runner := &fakeRunner{result: jobresult.Result{Failed: 1, Items: []jobresult.Item{{
		URL: "https://a.test", Outcome: jobresult.Failed, Tier: "local", Step: "local+chrome", Attempts: attempts,
	}}}}
	failed := scrapeOutput(t, callScrape(t, runner, map[string]any{"url": "https://a.test", "ladder": []string{"local", "local+chrome"}}))
	if failed.Step != "local+chrome" || !reflect.DeepEqual(failed.Attempts, attempts) {
		t.Errorf("failed page = %+v, want its step and attempts", failed.Page)
	}

	runner = &fakeRunner{lines: []string{`{"url":"https://a.test","status":200,"tier":"local","step":"local+chrome"}`}}
	if page := scrapeOutput(t, callScrape(t, runner, map[string]any{"url": "https://a.test"})); page.Step != "local+chrome" {
		t.Errorf("page = %+v, want step local+chrome", page.Page)
	}
}
