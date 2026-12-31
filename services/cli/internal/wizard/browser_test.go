package wizard

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/Decodo/pobear/pkg/jobspec"
	"github.com/Decodo/pobear/services/cli/internal/telemetry"
	"github.com/Decodo/pobear/services/core"
)

func testSession(t *testing.T) session {
	t.Helper()
	return session{ctx: t.Context(), browsers: []string{"chrome", "brave"}, jobs: &jobTracker{}}
}

func TestBrowserSpec(t *testing.T) {
	tests := []struct {
		name        string
		config      fetchConfig
		wantUse     string
		wantProfile string
		wantErr     string
	}{
		{name: "browser alone fetches directly", config: fetchConfig{browser: "chrome", profile: "chrome"}, wantUse: "local"},
		{name: "browser with Local", config: fetchConfig{browser: "chrome", profile: "firefox", localConfigured: true}, wantUse: "local"},
		{name: "browser with Proxy", config: fetchConfig{browser: "chrome", profile: "chrome", proxyURL: "http://p.test"}, wantUse: "proxy"},
		{name: "browser with Local and Proxy", config: fetchConfig{browser: "chrome", localConfigured: true, proxyURL: "http://p.test"}, wantErr: "Browser works with Local or Proxy, not both: use Ladder"},
		{name: "browser with Provider", config: fetchConfig{browser: "chrome", providerName: "decodo"}, wantErr: "Browser can't be combined with Provider: use Ladder"},
		{name: "no browser", config: fetchConfig{profile: "firefox", localConfigured: true}, wantUse: "local", wantProfile: "firefox"},
		{name: "nothing set", config: fetchConfig{profile: "chrome"}, wantErr: "configure at least one of Local/Proxy/Provider"},
	}
	for _, tt := range tests {
		scrape, crawl := newFormState(), newCrawlFormState()
		scrape.url, crawl.startingURL = "https://a.test", "https://a.test"
		scrape.fetchConfig, crawl.fetchConfig = tt.config, tt.config
		builds := map[string]func() (*jobspec.Spec, error){
			"scrape": func() (*jobspec.Spec, error) { return buildJobSpec(scrape, t.TempDir()) },
			"crawl":  func() (*jobspec.Spec, error) { return buildCrawlJobSpec(crawl, t.TempDir()) },
		}
		for form, build := range builds {
			t.Run(form+" "+tt.name, func(t *testing.T) {
				spec, err := build()
				if tt.wantErr != "" {
					if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
						t.Errorf("err = %v, want %q", err, tt.wantErr)
					}
					return
				}
				if err != nil {
					t.Fatal(err)
				}
				if f := spec.Fetch; f.Use != tt.wantUse || f.Browser != tt.config.browser || f.Profile != tt.wantProfile || f.Ladder.Climb {
					t.Errorf("fetch = %+v, want use %q, browser %q, profile %q, no ladder", f, tt.wantUse, tt.config.browser, tt.wantProfile)
				}
			})
		}
	}
}

func fieldIndex(t *testing.T, fields []field, name string) int {
	t.Helper()
	i := slices.IndexFunc(fields, func(f field) bool { return f.name == name })
	if i < 0 {
		t.Fatalf("no %q field", name)
	}
	return i
}

func TestBrowserRow(t *testing.T) {
	t.Run("scrape", func(t *testing.T) {
		f := newScrapeForm(nil, testSession(t))
		f.cursor = fieldIndex(t, f.fields, browserFieldName)
		for _, want := range []string{"chrome", "brave", ""} {
			f.Update(tea.KeyMsg{Type: tea.KeyRight})
			if f.state.browser != want || f.fields[f.cursor].name != browserFieldName {
				t.Fatalf("browser = %q with the cursor on %q, want %q on the browser row", f.state.browser, f.fields[f.cursor].name, want)
			}
		}
	})
	t.Run("crawl", func(t *testing.T) {
		f := newCrawlForm(nil, testSession(t))
		f.cursor = fieldIndex(t, f.fields, browserFieldName)
		f.Update(tea.KeyMsg{Type: tea.KeyRight})
		if f.state.browser != "chrome" {
			t.Fatalf("browser = %q, want chrome", f.state.browser)
		}
	})
}

func TestRunRefusesBrowserWithProvider(t *testing.T) {
	scrape, crawl := newScrapeForm(nil, testSession(t)), newCrawlForm(nil, testSession(t))
	scrape.state.url, crawl.state.startingURL = "https://a.test", "https://a.test"
	for _, c := range []*fetchConfig{&scrape.state.fetchConfig, &crawl.state.fetchConfig} {
		c.browser, c.providerName = "chrome", "decodo"
	}
	scrape.rebuild()
	crawl.rebuild()
	scrape.cursor = fieldIndex(t, scrape.fields, runActionName)
	crawl.cursor = fieldIndex(t, crawl.fields, runActionName)

	_, scrapeCmd := scrape.Update(tea.KeyMsg{Type: tea.KeyEnter})
	_, crawlCmd := crawl.Update(tea.KeyMsg{Type: tea.KeyEnter})

	want := "✗ Browser can't be combined with Provider: use Ladder, e.g. local+chrome,provider"
	if scrapeCmd != nil || scrape.status != want {
		t.Errorf("scrape status = %q, want %q and no run", scrape.status, want)
	}
	if crawlCmd != nil || crawl.status != want {
		t.Errorf("crawl status = %q, want %q and no run", crawl.status, want)
	}
}

func TestBrowserIsIgnoredWithAQueryTemplate(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "acme.yaml"), []byte(queryTemplatesManifest), 0o600); err != nil {
		t.Fatal(err)
	}
	s := newFormState()
	s.url, s.queryInput = "iphone", true
	s.browser, s.providerName, s.templateName = "chrome", "acme", "search"

	if i := slices.IndexFunc(computeFields(s), func(f field) bool { return f.name == browserFieldName }); i >= 0 {
		t.Error("the Browser row is shown for a query template")
	}
	spec, err := buildJobSpec(s, dir)
	if err != nil {
		t.Fatal(err)
	}
	if spec.Fetch.Browser != "" || spec.Fetch.Use != "provider" {
		t.Errorf("fetch = %+v, want the provider without a browser", spec.Fetch)
	}
}

func TestBrowserNames(t *testing.T) {
	added, broken := t.TempDir(), t.TempDir()
	for path, content := range map[string]string{
		filepath.Join(added, "brave.yaml"): "name: brave\nexecutable: /opt/brave\n",
		filepath.Join(broken, "bad.yaml"):  "nonsense: 1\n",
	} {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for name, tt := range map[string]struct {
		dir  string
		want []string
	}{
		"added":     {added, []string{"chrome", "brave"}},
		"no folder": {filepath.Join(added, "none"), []string{"chrome"}},
		"broken":    {broken, []string{"chrome"}},
	} {
		t.Run(name, func(t *testing.T) {
			if got := browserNames(tt.dir); !slices.Equal(got, tt.want) {
				t.Errorf("browserNames() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestStoppedTrackerStartsNoJobs(t *testing.T) {
	s := session{ctx: t.Context(), paths: core.Paths{}, jobs: &jobTracker{}}
	if n := s.jobs.stop(); n != 0 {
		t.Fatalf("%d jobs running, want none", n)
	}
	if msg := startRun(s, newFormState(), nil)(); msg != nil {
		t.Errorf("startRun() = %v, want nothing after the wizard quit", msg)
	}
	s.jobs.wait()
}

func TestEachWizardRunIsOneTelemetryRun(t *testing.T) {
	env := map[string]string{telemetry.EnvVar: "on", telemetry.DebugEnvVar: "1"}
	var out bytes.Buffer
	recorder := telemetry.NewRecorder(&telemetry.Consent{
		Path:   filepath.Join(t.TempDir(), "telemetry.json"),
		Getenv: func(name string) string { return env[name] },
	}, telemetry.Destination{}).WithOut(&out)
	s := session{ctx: t.Context(), paths: core.Paths{Providers: t.TempDir()}, jobs: &jobTracker{}, telemetry: recorder}
	state := newFormState()
	state.url, state.localConfigured = "http://127.0.0.1:1", true
	crawl := newCrawlFormState()
	crawl.startingURL, crawl.localConfigured = "http://127.0.0.1:1", true

	startRun(s, state, nil)()
	startCrawlRun(s, crawl, nil)()

	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("printed %q, want one event per run", lines)
	}
	for _, line := range lines {
		if !strings.Contains(line, `"outcome":"failed"`) || !strings.Contains(line, `"items_failed":1`) {
			t.Errorf("event %q, want a failed run with one failed page", line)
		}
	}
}
