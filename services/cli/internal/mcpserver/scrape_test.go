package mcpserver_test

import (
	"errors"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Decodo/pobear/pkg/fault"
	"github.com/Decodo/pobear/pkg/jobresult"
	"github.com/Decodo/pobear/pkg/jobspec"
	"github.com/Decodo/pobear/services/cli/internal/mcpserver"
)

func callScrape(t *testing.T, runner *fakeRunner, args map[string]any) *mcp.CallToolResult {
	t.Helper()
	return callTool(t, runner, "scrape", args)
}

func scrapeOutput(t *testing.T, res *mcp.CallToolResult) mcpserver.ScrapeOutput {
	t.Helper()
	return structured[mcpserver.ScrapeOutput](t, res)
}

func TestScrapeReturnsMarkdown(t *testing.T) {
	runner := &fakeRunner{
		lines:  []string{`{"url":"https://a.test","finalUrl":"https://a.test/home","status":200,"tier":"local","data":{"markdown-only-main":"# A"}}`},
		result: jobresult.Result{Succeeded: 1, Items: []jobresult.Item{{URL: "https://a.test", Outcome: jobresult.Succeeded}}},
	}

	res := callScrape(t, runner, map[string]any{"url": "https://a.test"})
	out := scrapeOutput(t, res)

	want := mcpserver.Page{URL: "https://a.test", FinalURL: "https://a.test/home", OK: true, Status: 200, Tier: "local", Markdown: "# A"}
	if !jsonEqual(out.Page, want) {
		t.Errorf("page = %+v, want %+v", out.Page, want)
	}
	if got := runner.spec.Stages; len(got) != 1 || got[0].Use != "markdown-only-main" {
		t.Errorf("stages = %+v, want markdown-only-main by default", got)
	}
	if !strings.Contains(resultText(res), `"markdown":"# A"`) {
		t.Errorf("text content = %q, want the page as JSON", resultText(res))
	}
}

func TestScrapeBlockedPageCarriesTierAndReason(t *testing.T) {
	attempts := []jobresult.Attempt{{Tier: "local", Status: 403, Reason: "status-403", Ms: 12}, {Tier: "proxy", Status: 403, Reason: "cf-challenge", Ms: 40}}
	runner := &fakeRunner{result: jobresult.Result{
		Failed: 1,
		Kinds:  []fault.Kind{fault.Blocked},
		Errors: []string{"https://a.test: blocked"},
		Items: []jobresult.Item{{
			URL: "https://a.test", Outcome: jobresult.Failed, Kind: fault.Blocked, Err: "blocked: cf-challenge",
			Tier: "proxy", Status: 403, Reason: "cf-challenge", Attempts: attempts,
		}},
	}}

	out := scrapeOutput(t, callScrape(t, runner, map[string]any{"url": "https://a.test", "ladder": true}))

	want := mcpserver.Page{
		URL: "https://a.test", Status: 403, Tier: "proxy", BlockReason: "cf-challenge",
		Attempts: attempts, Error: "blocked: cf-challenge", Kind: "blocked",
	}
	if !jsonEqual(out.Page, want) {
		t.Errorf("page = %+v, want %+v", out.Page, want)
	}
}

func TestScrapeBuildsSpecFromInput(t *testing.T) {
	runner := &fakeRunner{lines: []string{`{"url":"https://a.test","status":200,"tier":"proxy","data":{"markdown":"# A","price":"9.99"}}`}}

	out := scrapeOutput(t, callScrape(t, runner, map[string]any{
		"url":     "https://a.test",
		"extract": "markdown",
		"css":     map[string]any{"price": ".price"},
		"proxy":   "http://proxy.test:8080",
		"headers": map[string]any{"Accept-Language": "lt"},
		"expect":  "main",
		"timeout": "5s",
	}))

	if out.Markdown != "# A" || out.Data["price"] != "9.99" || out.Data["markdown"] != nil {
		t.Errorf("page = %+v, want markdown lifted out and price left in data", out.Page)
	}
	spec := runner.spec
	if !slices.Equal(spec.Source.URLs, []string{"https://a.test"}) {
		t.Errorf("source urls = %v", spec.Source.URLs)
	}
	f := spec.Fetch
	if f.Use != "proxy" || f.Proxy != "http://proxy.test:8080" || f.Expect != "main" || f.Timeout != "5s" {
		t.Errorf("fetch = %+v, want proxy with expect main and timeout 5s", f)
	}
	if f.Headers["Accept-Language"] != "lt" {
		t.Errorf("fetch headers = %v, want Accept-Language: lt", f.Headers)
	}
	wantStages := []jobspec.Stage{{Use: "markdown"}, {Use: "css", Fields: map[string]string{"price": ".price"}}}
	if !slices.EqualFunc(spec.Stages, wantStages, func(a, b jobspec.Stage) bool {
		return a.Use == b.Use && maps.Equal(a.Fields, b.Fields)
	}) {
		t.Errorf("stages = %+v, want %+v", spec.Stages, wantStages)
	}
}

func TestToolsPassTheBrowser(t *testing.T) {
	tests := []struct {
		name        string
		args        map[string]any
		wantUse     string
		wantBrowser string
	}{
		{name: "none", args: map[string]any{}, wantUse: "local"},
		{name: "render", args: map[string]any{"render": true}, wantUse: "local", wantBrowser: "chrome"},
		{name: "browser", args: map[string]any{"browser": "brave"}, wantUse: "local", wantBrowser: "brave"},
		{name: "browser through a proxy", args: map[string]any{"browser": "brave", "render": true, "proxy": "http://proxy.test"}, wantUse: "proxy", wantBrowser: "brave"},
	}
	for _, tool := range []string{"scrape", "crawl"} {
		for _, tt := range tests {
			t.Run(tool+" "+tt.name, func(t *testing.T) {
				runner := &fakeRunner{}
				args := maps.Clone(tt.args)
				args["url"] = "https://a.test"

				if res := callTool(t, runner, tool, args); res.IsError {
					t.Fatalf("tool error: %s", resultText(res))
				}
				if f := runner.spec.Fetch; f.Use != tt.wantUse || f.Browser != tt.wantBrowser {
					t.Errorf("fetch = %+v, want use %q and browser %q", f, tt.wantUse, tt.wantBrowser)
				}
			})
		}
	}
}

func TestToolsNameTheInputInRunErrors(t *testing.T) {
	for _, tool := range []string{"scrape", "crawl"} {
		t.Run(tool, func(t *testing.T) {
			runner := &fakeRunner{kind: fault.Spec, err: &jobspec.ValidationError{
				Field: "fetch.browser", Message: "`fetch.browser` must be one of `chrome`, got \"crome\"",
			}}

			res := callTool(t, runner, tool, map[string]any{"url": "https://a.test", "browser": "crome"})

			if want := `browser must be one of chrome, got "crome"`; !res.IsError || resultText(res) != want {
				t.Errorf("error %v, text %q; want a tool error %q", res.IsError, resultText(res), want)
			}
		})
	}
}

func TestScrapePassesTagFilters(t *testing.T) {
	runner := &fakeRunner{lines: []string{`{"url":"https://a.test","status":200,"data":{"markdown-only-main":"# A"}}`}}

	scrapeOutput(t, callScrape(t, runner, map[string]any{
		"url":         "https://a.test",
		"includeTags": []string{"article", ".post, .story"},
		"excludeTags": []string{".promo"},
	}))

	want := jobspec.Stage{Use: "markdown-only-main", IncludeTags: []string{"article", ".post, .story"}, ExcludeTags: []string{".promo"}}
	if got := runner.spec.Stages; len(got) != 1 || !reflect.DeepEqual(got[0], want) {
		t.Errorf("stages = %+v, want [%+v]", got, want)
	}
}

func TestScrapeRawReturnsBody(t *testing.T) {
	runner := &fakeRunner{lines: []string{`{"url":"https://a.test","status":200,"tier":"local","data":{"raw":"<html></html>"}}`}}

	out := scrapeOutput(t, callScrape(t, runner, map[string]any{"url": "https://a.test", "extract": "raw"}))

	if out.Body != "<html></html>" || out.Markdown != "" || out.Data != nil {
		t.Errorf("page = %+v, want the raw body only", out.Page)
	}
}

func TestScrapeErrorsAreToolErrors(t *testing.T) {
	tests := []struct {
		name      string
		args      map[string]any
		runner    *fakeRunner
		wantText  string
		wantCalls int
	}{
		{
			name:     "relative url",
			args:     map[string]any{"url": "/pricing"},
			wantText: `url must be an absolute http or https URL, got "/pricing"`,
		},
		{
			name:     "proxy and provider without ladder",
			args:     map[string]any{"url": "https://a.test", "proxy": "http://proxy.test", "provider": "acme"},
			wantText: "both proxy and provider are set -- add ladder to escalate between them, or remove one",
		},
		{
			name:     "unknown extractor",
			args:     map[string]any{"url": "https://a.test", "extract": "pdf"},
			wantText: `extract must be one of raw, markdown, markdown-only-main, got "pdf"`,
		},
		{
			name:     "empty css field name",
			args:     map[string]any{"url": "https://a.test", "css": map[string]any{"": ".price"}},
			wantText: "css key can't be empty",
		},
		{
			name:     "empty header name",
			args:     map[string]any{"url": "https://a.test", "headers": map[string]any{"": "v"}},
			wantText: "headers key can't be empty",
		},
		{
			name:     "header name of only spaces",
			args:     map[string]any{"url": "https://a.test", "headers": map[string]any{"  ": "v"}},
			wantText: "headers key can't be empty",
		},
		{
			name:     "header names that differ only in case",
			args:     map[string]any{"url": "https://a.test", "headers": map[string]any{"Accept": "a", "accept": "b"}},
			wantText: `headers "accept" duplicates "Accept"; header names are case-insensitive`,
		},
		{
			name:     "css key with an equals sign",
			args:     map[string]any{"url": "https://a.test", "css": map[string]any{"a=b": ".price"}},
			wantText: `css key "a=b" can't contain "="`,
		},
		{
			name:     "options key with an equals sign",
			args:     map[string]any{"url": "https://a.test", "options": map[string]any{"a=b": "v"}},
			wantText: `options key "a=b" can't contain "="`,
		},
		{
			name:     "header name with a colon",
			args:     map[string]any{"url": "https://a.test", "headers": map[string]any{"X-A:B": "v"}},
			wantText: `headers key "X-A:B" can't contain ":"`,
		},
		{
			name:     "options without a provider",
			args:     map[string]any{"url": "https://a.test", "options": map[string]any{"session": "7"}},
			wantText: "options needs provider to be set",
		},
		{
			name:     "extract css",
			args:     map[string]any{"url": "https://a.test", "extract": "css"},
			wantText: `extract must be one of raw, markdown, markdown-only-main, got "css"`,
		},
		{
			name:     "css field named after extract",
			args:     map[string]any{"url": "https://a.test", "extract": "raw", "css": map[string]any{"raw": "h1"}},
			wantText: `css field "raw" clashes with extract raw; rename the field`,
		},
		{
			name:     "invalid css selector",
			args:     map[string]any{"url": "https://a.test", "css": map[string]any{"title": "[["}},
			wantText: `css field "title" is not a valid CSS selector: expected identifier, found [ instead`,
		},
		{
			name:     "template without a provider",
			args:     map[string]any{"url": "https://a.test", "template": "universal"},
			wantText: "template needs provider to be set",
		},
		{
			name:     "geo without a provider",
			args:     map[string]any{"url": "https://a.test", "geo": "us"},
			wantText: "geo needs provider to be set",
		},
		{
			name:     "browser with a provider",
			args:     map[string]any{"url": "https://a.test", "browser": "chrome", "provider": "acme"},
			wantText: `browser can't be combined with provider; to use both, list the steps, e.g. ladder=["local+chrome", "provider+acme"]`,
		},
		{
			name:     "browser with a ladder",
			args:     map[string]any{"url": "https://a.test", "browser": "chrome", "ladder": true},
			wantText: `browser can't be combined with ladder on its own; list the steps, e.g. ladder=["local", "local+chrome"]`,
		},
		{
			name:     "render with a ladder and no provider",
			args:     map[string]any{"url": "https://a.test", "render": true, "ladder": true},
			wantText: `render without provider opens a browser, which can't be combined with ladder on its own; list the steps, e.g. ladder=["local", "local+chrome"]`,
		},
		{
			name:     "negative timeout",
			args:     map[string]any{"url": "https://a.test", "timeout": "-1s"},
			wantText: `timeout must be > 0, got "-1s"`,
		},
		{
			name:     "invalid timeout",
			args:     map[string]any{"url": "https://a.test", "timeout": "soon"},
			wantText: `timeout is not a valid duration: "soon"`,
		},
		{
			name:     "invalid step",
			args:     map[string]any{"url": "https://a.test", "ladder": []string{"local", "headless"}},
			wantText: `ladder: step "headless" must start with local, proxy or provider`,
		},
		{
			name:     "empty list of steps",
			args:     map[string]any{"url": "https://a.test", "ladder": []string{}},
			wantText: `ladder must be true, false or a list with at least one step, e.g. ["local", "local+chrome"]`,
		},
		{
			name:     "browser next to steps",
			args:     map[string]any{"url": "https://a.test", "ladder": []string{"local"}, "browser": "chrome"},
			wantText: "browser can't be combined with steps in ladder: name the browser in a step, e.g. local+chrome",
		},
		{
			name:     "step that needs a proxy",
			args:     map[string]any{"url": "https://a.test", "ladder": []string{"proxy"}},
			wantText: `ladder: step "proxy" needs proxy`,
		},
		{
			name:     "unused proxy",
			args:     map[string]any{"url": "https://a.test", "ladder": []string{"local"}, "proxy": "http://p.test"},
			wantText: "proxy isn't used by any step in ladder",
		},
		{
			name:     "options for several providers",
			args:     map[string]any{"url": "https://a.test", "ladder": []string{"provider+acme", "provider+beta"}, "options": map[string]any{"geo": "us"}},
			wantText: `geo and options don't say which provider they're for (acme, beta); use providers, e.g. {"acme": {"options": {"geo": "us"}}}`,
		},
		{
			name:     "template next to steps",
			args:     map[string]any{"url": "https://a.test", "ladder": []string{"provider+acme"}, "template": "page"},
			wantText: "template can't be combined with steps in ladder: a provider step uses the provider's default template",
		},
		{
			name:     "providers without steps",
			args:     map[string]any{"url": "https://a.test", "ladder": true, "provider": "acme", "providers": map[string]any{"acme": map[string]any{"options": map[string]any{"geo": "us"}}}},
			wantText: `providers needs a list of steps in ladder, e.g. ["local", "provider+decodo"]; without one, use provider, template and options`,
		},
		{
			name:     "providers next to options",
			args:     map[string]any{"url": "https://a.test", "ladder": []string{"provider+acme"}, "geo": "us", "providers": map[string]any{"acme": map[string]any{"options": map[string]any{"geo": "us"}}}},
			wantText: "providers can't be combined with geo or options; set them for each provider in providers",
		},
		{
			name:     "providers with an unused name",
			args:     map[string]any{"url": "https://a.test", "ladder": []string{"provider+acme"}, "providers": map[string]any{"beta": map[string]any{"options": map[string]any{"geo": "us"}}}},
			wantText: `providers: "beta" isn't used by any step in ladder`,
		},
		{
			name:     "tag filters without a markdown extract",
			args:     map[string]any{"url": "https://a.test", "extract": "raw", "excludeTags": []string{".promo"}},
			wantText: "excludeTags needs extract markdown or markdown-only-main",
		},
		{
			name:     "invalid tag selector",
			args:     map[string]any{"url": "https://a.test", "includeTags": []string{".post", "div["}},
			wantText: `includeTags has an invalid CSS selector "div[": expected identifier, found EOF instead`,
		},
		{
			name:      "runner failure",
			args:      map[string]any{"url": "https://a.test"},
			runner:    &fakeRunner{kind: fault.Auth, err: errors.New("credential rejected")},
			wantText:  "auth: credential rejected",
			wantCalls: 1,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			runner := tt.runner
			if runner == nil {
				runner = &fakeRunner{}
			}

			res := callScrape(t, runner, tt.args)

			if !res.IsError {
				t.Fatalf("IsError = false, want a tool error; content = %s", resultText(res))
			}
			if got := resultText(res); got != tt.wantText {
				t.Errorf("text = %q, want %q", got, tt.wantText)
			}
			if runner.calls != tt.wantCalls {
				t.Errorf("runner calls = %d, want %d", runner.calls, tt.wantCalls)
			}
		})
	}
}

func TestScrapeTruncatesLongContent(t *testing.T) {
	runner := &fakeRunner{lines: []string{`{"url":"https://a.test","status":200,"tier":"local","data":{"markdown-only-main":"ąčęėį"}}`}}

	out := scrapeOutput(t, callScrape(t, runner, map[string]any{"url": "https://a.test", "maxChars": 3}))

	if out.Markdown != "ąčę" || !out.Truncated {
		t.Errorf("markdown = %q, truncated = %v, want the first 3 characters, truncated", out.Markdown, out.Truncated)
	}
}
