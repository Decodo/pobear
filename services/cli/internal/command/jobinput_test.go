package command

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Decodo/pobear/pkg/exitcode"
	"github.com/Decodo/pobear/services/cli/internal/providerator"
)

const acmeManifest = `name: acme
endpoint: http://127.0.0.1:1/api
auth: {type: bearer, credential: token}
request: {body: {url: "{{ .URL }}"}}
response: {body: "$.content"}
`

func testProviders(t *testing.T) *providerator.Providerator {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "acme.yaml"), []byte(acmeManifest), 0o600); err != nil {
		t.Fatal(err)
	}
	return providerator.New(dir)
}

func TestBuildJobInputErrors(t *testing.T) {
	tests := []struct {
		name    string
		params  JobParams
		wantMsg string
	}{
		{"proxy and provider without ladder", JobParams{Proxy: "http://p.test", Provider: "acme"}, "both --proxy and --provider are set"},
		{"profile set explicitly with provider", JobParams{Provider: "acme", Profile: "firefox", ProfileSet: true}, "--profile requires --proxy or the local tier"},
		{"expect set but empty", JobParams{ExpectSet: true}, "--expect needs a CSS selector"},
		{"unknown provider", JobParams{Provider: "nope"}, `unknown provider "nope"`},
		{"css field without a selector", JobParams{CSS: []string{"price"}}, `invalid --css "price", want name=selector`},
		{"unknown extract", JobParams{Extract: "bogus"}, `--extract must be one of raw, markdown, markdown-only-main, got "bogus"`},
		{"extract css", JobParams{Extract: "css"}, `--extract must be one of raw, markdown, markdown-only-main, got "css"`},
		{"extract plugin", JobParams{Extract: "plugin"}, `--extract must be one of raw, markdown, markdown-only-main, got "plugin"`},
		{"template without a provider", JobParams{Template: "universal"}, "--template needs --provider to be set"},
		{"render with a provider that has no such option", JobParams{Render: true, Provider: "acme"}, `acme has no option "render"`},
		{"browser set but empty", JobParams{BrowserSet: true, Render: true}, "--browser needs a browser name, e.g. chrome"},
		{"browser with a provider", JobParams{Browser: "chrome", Provider: "acme"}, "--browser can't be combined with --provider; to use both, list the steps, e.g. --ladder=local+chrome,provider+acme"},
		{"browser with a ladder", JobParams{Browser: "chrome", Ladder: true}, "--browser can't be combined with --ladder on its own; list the steps, e.g. --ladder=local,local+chrome"},
		{"browser with a ladder to a provider", JobParams{Browser: "chrome", Ladder: true, Provider: "acme"}, "--browser can't be combined with --provider; to use both"},
		{"browser with a typed profile", JobParams{Browser: "chrome", Profile: "chrome", ProfileSet: true}, "--browser can't be combined with --profile: the browser uses its own TLS and headers"},
		{"render on a ladder without a provider", JobParams{Render: true, Ladder: true}, "--render without --provider opens a browser, which can't be combined with --ladder on its own; list the steps, e.g. --ladder=local,local+chrome"},
		{"render with other provider options", JobParams{Render: true, Geo: "us"}, "--geo needs --provider to be set"},
		{"geo without a provider", JobParams{Geo: "us"}, "--geo needs --provider to be set"},
		{"opt without a provider", JobParams{Opts: []string{"session=7"}}, "--opt needs --provider to be set"},
		{"opt without = and without a provider", JobParams{Opts: []string{"session"}}, "--opt needs --provider to be set"},
		{"template on a ladder without a provider", JobParams{Ladder: true, Proxy: "http://p.test", Template: "universal"}, "--template needs --provider to be set"},
		{"css field named after extract", JobParams{Extract: "raw", CSS: []string{"raw=h1"}}, `--css field "raw" clashes with --extract raw; rename the field`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, _, cerr := buildJobInput(tt.params, testProviders(t), "", scrapeURLs, false)
			if cerr == nil {
				t.Fatalf("expected an error containing %q", tt.wantMsg)
			}
			if cerr.code != exitcode.UsageError {
				t.Errorf("exit code = %d, want %d", cerr.code, exitcode.UsageError)
			}
			if !strings.Contains(cerr.message, tt.wantMsg) {
				t.Errorf("message = %q, want it to contain %q", cerr.message, tt.wantMsg)
			}
		})
	}
}

func TestBuildJobInputLocal(t *testing.T) {
	p := JobParams{
		Profile: "chrome", Timeout: "10s", Extract: "markdown", Headers: []string{"X-Test: 1"}, Expect: "#main",
		Concurrency: 4, Retries: 2, RPS: 5, MaxProviderRequests: 0, KeepBody: true,
	}
	in, warnings, cerr := buildJobInput(p, testProviders(t), "", scrapeURLs, false)
	if cerr != nil {
		t.Fatalf("buildJobInput: %v", cerr)
	}
	if len(warnings) != 0 {
		t.Errorf("warnings = %v, want none", warnings)
	}
	if in.FetchUse != "local" || in.Profile != "chrome" || in.Timeout != "10s" || in.Expect != "#main" || !in.SinkBody {
		t.Errorf("input = %+v, want local/chrome/10s/#main with SinkBody", in)
	}
	if len(in.Stages) != 1 || in.Stages[0].Use != "markdown" {
		t.Errorf("Stages = %+v, want one markdown stage", in.Stages)
	}
	if in.Headers["X-Test"] != "1" {
		t.Errorf("Headers = %v, want X-Test: 1", in.Headers)
	}
	if *in.Concurrency != 4 || *in.Retries != 2 || *in.RPS != 5 {
		t.Errorf("limits = %d/%d/%d, want 4/2/5", *in.Concurrency, *in.Retries, *in.RPS)
	}
	if in.URLs != nil || in.Crawl != nil || in.SinkUse != "" {
		t.Errorf("input = %+v, want source and sink left to the caller", in)
	}
}

func TestBuildJobInputProviderDropsProfile(t *testing.T) {
	in, _, cerr := buildJobInput(JobParams{Provider: "acme", Profile: "chrome"}, testProviders(t), "", scrapeURLs, false)
	if cerr != nil {
		t.Fatalf("buildJobInput: %v", cerr)
	}
	if in.FetchUse != "provider" || in.Provider != "acme" || in.Profile != "" {
		t.Errorf("input = %+v, want provider acme with no profile", in)
	}
}

func TestBuildJobInputBrowser(t *testing.T) {
	tests := []struct {
		name        string
		params      JobParams
		wantUse     string
		wantBrowser string
		wantProfile string
	}{
		{"no browser", JobParams{}, "local", "", "chrome"},
		{"browser", JobParams{Browser: "brave"}, "local", "brave", ""},
		{"browser through a proxy", JobParams{Browser: "brave", Proxy: "http://p.test"}, "proxy", "brave", ""},
		{"render", JobParams{Render: true}, "local", "chrome", ""},
		{"render through a proxy", JobParams{Render: true, Proxy: "http://p.test"}, "proxy", "chrome", ""},
		{"render adds nothing to a named browser", JobParams{Render: true, Browser: "brave"}, "local", "brave", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.params.Profile = "chrome"
			in, _, cerr := buildJobInput(tt.params, testProviders(t), "", scrapeURLs, false)
			if cerr != nil {
				t.Fatalf("buildJobInput: %v", cerr)
			}
			if in.FetchUse != tt.wantUse || in.Browser != tt.wantBrowser || in.Profile != tt.wantProfile || len(in.Options) != 0 {
				t.Errorf("use %q, browser %q, profile %q, options %v; want %q, %q, %q and no options",
					in.FetchUse, in.Browser, in.Profile, in.Options, tt.wantUse, tt.wantBrowser, tt.wantProfile)
			}
		})
	}
}
