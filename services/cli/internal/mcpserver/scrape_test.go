package mcpserver_test

import (
	"errors"
	"maps"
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
	if !pageEqual(out.Page, want) {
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
	if !pageEqual(out.Page, want) {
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
			wantText: "both proxy and provider are set",
		},
		{
			name:     "unknown extractor",
			args:     map[string]any{"url": "https://a.test", "extract": "pdf"},
			wantText: "pdf",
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
			wantText: "`fetch.options` requires `fetch.use: provider`",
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
			if !strings.Contains(resultText(res), tt.wantText) {
				t.Errorf("text = %q, want it to contain %q", resultText(res), tt.wantText)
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
