package wizard

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/Decodo/pobear/pkg/jobresult"
	"github.com/Decodo/pobear/pkg/jobspec"
	"github.com/Decodo/pobear/services/cli/internal/providerator"
	"github.com/Decodo/pobear/services/core"
)

func ladderProviders(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, name := range []string{"acme", "beta"} {
		manifest := strings.Replace(`name: NAME
endpoint: http://127.0.0.1:1/api
auth: {type: bearer, credential: token}
options: [{name: geo, type: string}, {name: render, type: bool}]
request: {body: {url: "{{ .URL }}", geo: "{{ .Options.geo }}", render: "{{ .Options.render }}"}}
response: {body: "$.content"}
`, "NAME", name, 1)
		if err := os.WriteFile(filepath.Join(dir, name+".yaml"), []byte(manifest), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for name, first := range map[string]string{"multi": "default: true, ", "choosy": ""} {
		manifest := "name: " + name + "\nendpoint: http://127.0.0.1:1/api\nauth: {type: bearer, credential: token}\ntemplates:\n" +
			"  - {name: page, " + first + "request: {body: {url: \"{{ .URL }}\"}}}\n  - {name: product, request: {body: {url: \"{{ .URL }}\"}}}\nresponse: {body: \"$.content\"}\n"
		if err := os.WriteFile(filepath.Join(dir, name+".yaml"), []byte(manifest), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	finder := "name: finder\nendpoint: http://127.0.0.1:1/api\nauth: {type: bearer, credential: token}\ntemplates:\n" +
		"  - {name: search, default: true, input: query, request: {body: {q: \"{{ .Query }}\"}}}\n  - {name: page, request: {body: {url: \"{{ .URL }}\"}}}\nresponse: {body: \"$.content\"}\n"
	if err := os.WriteFile(filepath.Join(dir, "finder.yaml"), []byte(finder), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestLadderSpec(t *testing.T) {
	dir := ladderProviders(t)
	local, chrome := jobspec.Step{Route: "local"}, jobspec.Step{Route: "local", Browser: "chrome"}
	tests := []struct {
		name    string
		config  fetchConfig
		want    jobspec.Fetch
		wantErr string
	}{
		{name: "spaces only", config: fetchConfig{ladder: " ", localConfigured: true, profile: "chrome"}, want: jobspec.Fetch{Use: "local", Profile: "chrome"}},
		{name: "no tier needed", config: fetchConfig{ladder: "local, local+chrome", profile: "chrome"}, want: jobspec.Fetch{Ladder: jobspec.Ladder{Steps: []jobspec.Step{local, chrome}}, Profile: "chrome"}},
		{name: "Local sets the profile", config: fetchConfig{ladder: "local,local+chrome", localConfigured: true, profile: "firefox"}, want: jobspec.Fetch{Ladder: jobspec.Ladder{Steps: []jobspec.Step{local, chrome}}, Profile: "firefox"}},
		{name: "Local with only a browser step", config: fetchConfig{ladder: "local+chrome", localConfigured: true, profile: "firefox"}, want: jobspec.Fetch{Ladder: jobspec.Ladder{Steps: []jobspec.Step{chrome}}}},
		{
			name:   "tier settings and a second provider",
			config: fetchConfig{ladder: "proxy+chrome,provider+render,provider+beta", proxyURL: "http://p.test", profile: "chrome", providerName: "acme", providerOptions: map[string]string{"geo": "de"}},
			want: jobspec.Fetch{
				Ladder: jobspec.Ladder{Steps: []jobspec.Step{{Route: "proxy", Browser: "chrome"}, {Route: "provider", Render: true}, {Route: "provider", Provider: "beta"}}},
				Proxy:  "http://p.test", Name: "acme", Options: map[string]any{"geo": "de"},
			},
		},
		{name: "default template", config: fetchConfig{ladder: "provider", providerName: "multi", templateName: "page"}, want: jobspec.Fetch{Ladder: jobspec.Ladder{Steps: []jobspec.Step{{Route: "provider"}}}, Name: "multi"}},
		{name: "another template", config: fetchConfig{ladder: "provider", providerName: "multi", templateName: "product"}, wantErr: "✗ Ladder only works with the default template: set Template to page"},
		{name: "no default template", config: fetchConfig{ladder: "provider", providerName: "choosy"}, wantErr: "✗ Ladder can't use choosy: none of its templates is the default"},
		{name: "default template takes a query", config: fetchConfig{ladder: "provider", providerName: "finder", templateName: "page"}, wantErr: "✗ Ladder can't use finder: its default template takes a query"},
		{name: "invalid step", config: fetchConfig{ladder: "local,headless"}, wantErr: `✗ Ladder: step "headless" must start with local, proxy or provider`},
		{name: "Browser row", config: fetchConfig{ladder: "local", browser: "chrome"}, wantErr: "✗ Browser can't be combined with Ladder: name it in a step, e.g. local+chrome"},
		{name: "unused Local", config: fetchConfig{ladder: "local", localConfigured: true, proxyURL: "http://p.test", profile: "chrome"}, wantErr: "✗ Proxy isn't used by any step in Ladder"},
		{name: "unused Proxy", config: fetchConfig{ladder: "proxy", localConfigured: true, proxyURL: "http://p.test"}, wantErr: "✗ Local isn't used by any step in Ladder"},
		{name: "unused Provider", config: fetchConfig{ladder: "local", providerName: "acme"}, wantErr: "✗ Provider isn't used by any step in Ladder"},
		{name: "missing Proxy", config: fetchConfig{ladder: "local,proxy+chrome"}, wantErr: `✗ Ladder: step "proxy+chrome" needs Proxy to be set up`},
		{name: "missing Provider", config: fetchConfig{ladder: "provider"}, wantErr: `✗ Ladder: step "provider" needs Provider to be set up, or a provider's name in the step, e.g. provider+decodo`},
		{name: "repeated step", config: fetchConfig{ladder: "local,local"}, wantErr: `✗ Ladder: step "local" is the same as step 1, "local"`},
	}
	for _, tt := range tests {
		scrape, crawl := newFormState(), newCrawlFormState()
		scrape.url, crawl.startingURL = "https://a.test", "https://a.test"
		scrape.fetchConfig, crawl.fetchConfig = tt.config, tt.config
		builds := map[string]func() (*jobspec.Spec, error){
			"scrape": func() (*jobspec.Spec, error) { return buildJobSpec(scrape, dir) },
			"crawl":  func() (*jobspec.Spec, error) { return buildCrawlJobSpec(crawl, dir) },
		}
		for form, build := range builds {
			t.Run(form+" "+tt.name, func(t *testing.T) {
				spec, err := build()
				if tt.wantErr != "" {
					if err == nil || formError(err) != tt.wantErr {
						t.Errorf("err = %v, want %q", err, tt.wantErr)
					}
					return
				}
				if err != nil {
					t.Fatal(err)
				}
				f := spec.Fetch
				got := jobspec.Fetch{Use: f.Use, Ladder: f.Ladder, Name: f.Name, Options: f.Options, Proxy: f.Proxy, Profile: f.Profile}
				if len(got.Options) == 0 {
					got.Options = nil
				}
				if !reflect.DeepEqual(got, tt.want) {
					t.Errorf("fetch = %+v, want %+v", got, tt.want)
				}
			})
		}
	}
}

func TestLadderRow(t *testing.T) {
	scrape, crawl := newScrapeForm(nil, testSession(t)), newCrawlForm(nil, testSession(t))
	scrape.cursor, crawl.cursor = fieldIndex(t, scrape.fields, ladderFieldName), fieldIndex(t, crawl.fields, ladderFieldName)
	scrape.refocus()
	crawl.refocus()
	long := "local,local+chrome,proxy,proxy+chrome,provider+acme,provider+beta+render"
	for _, f := range []tea.Model{scrape, crawl} {
		f.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(long)})
		focused := f.View()
		f.Update(tea.KeyMsg{Type: tea.KeyDown})
		for _, view := range []string{focused, f.View()} {
			if strings.Contains(view, "your own steps") || strings.Count(view, "\n") != strings.Count(focused, "\n") {
				t.Errorf("a long ladder doesn't stay on its row:\n%s", view)
			}
		}
	}
	if scrape.state.ladder != long || crawl.state.ladder != long {
		t.Errorf("ladder = %q and %q, want what was typed", scrape.state.ladder, crawl.state.ladder)
	}
}

func TestHiddenLadderDoesNotBlockAQuery(t *testing.T) {
	t.Setenv("POBEAR_PROVIDER_FINDER_TOKEN", "x")
	session := testSession(t)
	session.paths.Providers = ladderProviders(t)
	manifests, err := providerator.New(session.paths.Providers).Load()
	if err != nil {
		t.Fatal(err)
	}
	f := newScrapeForm(manifests, session)
	f.state.fetchConfig = fetchConfig{ladder: "local,provider+beta", providerName: "finder", templateName: "search"}
	f.state.url = "iphone"
	f.rebuild()
	f.cursor = fieldIndex(t, f.fields, runActionName)
	if _, cmd := f.Update(tea.KeyMsg{Type: tea.KeyEnter}); cmd == nil || f.status != "" {
		t.Errorf("status %q; want the run to start", f.status)
	}
}

func TestUnknownBrowserNamesTheLadderRow(t *testing.T) {
	state := newFormState()
	state.url, state.ladder = "http://127.0.0.1:1", "local,local+crome"
	status, _ := doRun(t.Context(), state, core.Paths{Providers: t.TempDir(), Browsers: t.TempDir()}, nil)
	if want := `✗ Ladder: the browser in step "local+crome" must be one of chrome`; status != want {
		t.Errorf("status %q, want %q", status, want)
	}
}

func TestResultsNameTheStep(t *testing.T) {
	line := `{"url":"https://a.test","status":200,"body":"hello","tier":"local","step":"local+chrome","attempts":[{"tier":"local","step":"local"},{"tier":"local","step":"local+chrome"}]}`
	rows := buildResultRows([]jobresult.Item{{URL: "https://a.test", Outcome: jobresult.Succeeded}}, parseSinkItems([]byte(line)), false)
	attempts, _ := rows[0].raw["attempts"].([]any)
	if rows[0].detail != "(local+chrome) hello" || rows[0].raw["step"] != "local+chrome" || len(attempts) != 2 {
		t.Errorf("detail %q, raw %v; want the step and both attempts", rows[0].detail, rows[0].raw)
	}
}

func TestLadderChecksEveryProvidersCredential(t *testing.T) {
	dir := ladderProviders(t)
	t.Setenv("POBEAR_PROVIDER_ACME_TOKEN", "x")
	c := fetchConfig{ladder: "provider,provider+beta", providerName: "acme"}
	if got := checkProviderCredential(c, dir, filepath.Join(dir, "none")); !strings.HasPrefix(got, `✗ provider "beta" has no credential`) {
		t.Errorf("checkProviderCredential() = %q, want beta's credential missing", got)
	}
}
