package mcpserver_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Decodo/pobear/pkg/fault"
	"github.com/Decodo/pobear/pkg/jobresult"
	"github.com/Decodo/pobear/pkg/jobspec"
	"github.com/Decodo/pobear/services/cli/internal/mcpserver"
)

func crawlOutput(t *testing.T, res *mcp.CallToolResult) mcpserver.CrawlOutput {
	t.Helper()
	return structured[mcpserver.CrawlOutput](t, res)
}

func TestCrawlReturnsPagesInOrder(t *testing.T) {
	runner := &fakeRunner{
		lines: []string{
			`{"url":"https://a.test/b","parentUrl":"https://a.test/","depth":1,"status":200,"tier":"local","data":{"markdown-only-main":"# B"}}`,
			`{"url":"https://a.test/","depth":0,"status":200,"tier":"local","data":{"markdown-only-main":"# Home"}}`,
			`{"url":"https://a.test/a","parentUrl":"https://a.test/","depth":1,"status":200,"tier":"local","data":{"markdown-only-main":"# A"}}`,
		},
		result: jobresult.Result{
			Succeeded: 3, Failed: 2, Skipped: 4,
			Items: []jobresult.Item{{
				URL: "https://a.test/a/deep", ParentURL: "https://a.test/a", Depth: 2,
				Outcome: jobresult.Failed, Kind: fault.Timeout, Err: "timed out", Tier: "local",
			}, {
				URL: "https://a.test/c", ParentURL: "https://a.test/", Depth: 1,
				Outcome: jobresult.Failed, Kind: fault.Blocked, Err: "blocked: status-403",
				Tier: "local", Status: 403, Reason: "status-403",
			}},
		},
	}

	out := crawlOutput(t, callTool(t, runner, "crawl", map[string]any{"url": "https://a.test/"}))

	want := []mcpserver.CrawledPage{
		{Page: mcpserver.Page{URL: "https://a.test/", OK: true, Status: 200, Tier: "local", Markdown: "# Home"}, Depth: 0},
		{Page: mcpserver.Page{URL: "https://a.test/a", ParentURL: "https://a.test/", OK: true, Status: 200, Tier: "local", Markdown: "# A"}, Depth: 1},
		{Page: mcpserver.Page{URL: "https://a.test/b", ParentURL: "https://a.test/", OK: true, Status: 200, Tier: "local", Markdown: "# B"}, Depth: 1},
		{Page: mcpserver.Page{URL: "https://a.test/c", ParentURL: "https://a.test/", Status: 403, Tier: "local", BlockReason: "status-403", Error: "blocked: status-403", Kind: "blocked"}, Depth: 1},
		{Page: mcpserver.Page{URL: "https://a.test/a/deep", ParentURL: "https://a.test/a", Tier: "local", Error: "timed out", Kind: "timeout"}, Depth: 2},
	}
	if !slices.EqualFunc(out.Pages, want, jsonEqual) {
		t.Errorf("pages =\n%+v\nwant\n%+v", out.Pages, want)
	}
	if out.Succeeded != 3 || out.Failed != 2 || out.Skipped != 4 {
		t.Errorf("counts = %d/%d/%d, want 3/2/4", out.Succeeded, out.Failed, out.Skipped)
	}
}

func TestCrawlDefaults(t *testing.T) {
	runner := &fakeRunner{}

	crawlOutput(t, callTool(t, runner, "crawl", map[string]any{"url": "https://a.test/"}))

	want := jobspec.CrawlSource{
		Seeds: []string{"https://a.test/"}, Depth: 1, MaxPages: 10, MaxDuration: "2m",
		Scope: "same-host", Robots: "respect",
	}
	if got := runner.spec.Source.Crawl; got == nil || !crawlSourceEqual(*got, want) {
		t.Errorf("crawl source = %+v, want %+v", got, want)
	}
	if got := runner.spec.Stages; len(got) != 1 || got[0].Use != "markdown-only-main" {
		t.Errorf("stages = %+v, want markdown-only-main by default", got)
	}
	if runner.spec.Limits.RPS != 16 {
		t.Errorf("rps = %d, want the crawl default 16", runner.spec.Limits.RPS)
	}
}

func TestCrawlBuildsSpecFromInput(t *testing.T) {
	runner := &fakeRunner{}

	crawlOutput(t, callTool(t, runner, "crawl", map[string]any{
		"url":          "https://a.test/",
		"depth":        3,
		"maxPages":     50,
		"maxDuration":  "30s",
		"scope":        "same-domain",
		"include":      []string{"/docs/*"},
		"exclude":      []string{"/docs/old/*"},
		"sitemap":      true,
		"ignoreRobots": true,
		"extract":      "markdown",
		"excludeTags":  []string{"nav"},
		"timeout":      "5s",
	}))

	want := jobspec.CrawlSource{
		Seeds: []string{"https://a.test/"}, Depth: 3, MaxPages: 50, MaxDuration: "30s", Scope: "same-domain",
		Include: []string{"/docs/*"}, Exclude: []string{"/docs/old/*"}, Sitemap: true, Robots: "ignore",
	}
	if got := runner.spec.Source.Crawl; got == nil || !crawlSourceEqual(*got, want) {
		t.Errorf("crawl source = %+v, want %+v", got, want)
	}
	if got := runner.spec.Stages; len(got) != 1 || got[0].Use != "markdown" || !slices.Equal(got[0].ExcludeTags, []string{"nav"}) {
		t.Errorf("stages = %+v, want markdown with excludeTags [nav]", got)
	}
	if runner.spec.Fetch.Timeout != "5s" {
		t.Errorf("fetch timeout = %q, want 5s", runner.spec.Fetch.Timeout)
	}
}

func TestCrawlTruncatesEachPage(t *testing.T) {
	runner := &fakeRunner{lines: []string{
		`{"url":"https://a.test/","depth":0,"status":200,"tier":"local","data":{"markdown-only-main":"ąčęėį"}}`,
		`{"url":"https://a.test/a","depth":1,"status":200,"tier":"local","data":{"markdown-only-main":"ok"}}`,
	}}

	out := crawlOutput(t, callTool(t, runner, "crawl", map[string]any{"url": "https://a.test/", "maxChars": 4}))

	if len(out.Pages) != 2 {
		t.Fatalf("pages = %+v, want 2", out.Pages)
	}
	if p := out.Pages[0]; p.Markdown != "ąčęė" || !p.Truncated {
		t.Errorf("long page = %q, truncated = %v, want the first 4 characters, truncated", p.Markdown, p.Truncated)
	}
	if p := out.Pages[1]; p.Markdown != "ok" || p.Truncated {
		t.Errorf("short page = %q, truncated = %v, want it whole", p.Markdown, p.Truncated)
	}
}

func TestCrawlCutsPagesAtTheDefaultMaxChars(t *testing.T) {
	long := strings.Repeat("a", 2500)
	runner := &fakeRunner{lines: []string{
		`{"url":"https://a.test/","depth":0,"status":200,"tier":"local","data":{"markdown-only-main":"` + long + `"}}`,
	}}

	out := crawlOutput(t, callTool(t, runner, "crawl", map[string]any{"url": "https://a.test/"}))

	if len(out.Pages) != 1 {
		t.Fatalf("pages = %+v, want 1", out.Pages)
	}
	if p := out.Pages[0]; p.Markdown != long[:2000] || !p.Truncated {
		t.Errorf("page = %d characters, truncated = %v, want the first 2000 characters, truncated", len(p.Markdown), p.Truncated)
	}
}

func TestCrawlErrorsAreToolErrors(t *testing.T) {
	tests := []struct {
		name     string
		args     map[string]any
		wantText string
	}{
		{
			name:     "relative url",
			args:     map[string]any{"url": "/docs"},
			wantText: `url must be an absolute http or https URL, got "/docs"`,
		},
		{
			name:     "unknown scope",
			args:     map[string]any{"url": "https://a.test/", "scope": "planet"},
			wantText: `scope must be one of same-host, same-domain, any, got "planet"`,
		},
		{
			name:     "header name with a colon",
			args:     map[string]any{"url": "https://a.test/", "headers": map[string]any{"X-A:B": "v"}},
			wantText: `headers key "X-A:B" can't contain ":"`,
		},
		{
			name:     "negative maxPages",
			args:     map[string]any{"url": "https://a.test/", "maxPages": -1},
			wantText: "maxPages must be > 0, got -1",
		},
		{
			name:     "negative depth",
			args:     map[string]any{"url": "https://a.test/", "depth": -1},
			wantText: "depth must be >= 0, got -1",
		},
		{
			name:     "malformed include glob",
			args:     map[string]any{"url": "https://a.test/", "include": []any{"["}},
			wantText: `include is not a valid glob pattern: "["`,
		},
		{
			name:     "malformed exclude glob",
			args:     map[string]any{"url": "https://a.test/", "exclude": []any{"["}},
			wantText: `exclude is not a valid glob pattern: "["`,
		},
		{
			name:     "a flag name inside a scope value is echoed unchanged",
			args:     map[string]any{"url": "https://a.test/", "scope": "a --depth b"},
			wantText: `scope must be one of same-host, same-domain, any, got "a --depth b"`,
		},
		{
			name:     "a backtick inside an include glob is echoed unchanged",
			args:     map[string]any{"url": "https://a.test/", "include": []any{"[`"}},
			wantText: "include is not a valid glob pattern: \"[`\"",
		},
		{
			name:     "zero maxDuration",
			args:     map[string]any{"url": "https://a.test/", "maxDuration": "0"},
			wantText: `maxDuration must be > 0, got "0"`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			runner := &fakeRunner{}

			res := callTool(t, runner, "crawl", tt.args)

			if !res.IsError {
				t.Fatalf("IsError = false, want a tool error; content = %s", resultText(res))
			}
			if got := resultText(res); got != tt.wantText {
				t.Errorf("text = %q, want %q", got, tt.wantText)
			}
			if runner.calls != 0 {
				t.Errorf("runner calls = %d, want 0", runner.calls)
			}
		})
	}
}

func crawlSourceEqual(a, b jobspec.CrawlSource) bool {
	return slices.Equal(a.Seeds, b.Seeds) && a.Depth == b.Depth && a.MaxPages == b.MaxPages &&
		a.MaxDuration == b.MaxDuration && a.Scope == b.Scope && slices.Equal(a.Include, b.Include) &&
		slices.Equal(a.Exclude, b.Exclude) && a.Sitemap == b.Sitemap && a.Robots == b.Robots
}

func TestDepthIsOnCrawlPagesOnly(t *testing.T) {
	line := `{"url":"https://a.test/","depth":0,"status":200,"tier":"local","data":{"markdown-only-main":"# Home"}}`

	crawl := structured[struct {
		Pages []map[string]any `json:"pages"`
	}](t, callTool(t, &fakeRunner{lines: []string{line}}, "crawl", map[string]any{"url": "https://a.test/"}))
	if len(crawl.Pages) != 1 {
		t.Fatalf("crawl pages = %d, want 1", len(crawl.Pages))
	}
	if depth, ok := crawl.Pages[0]["depth"]; !ok || depth != float64(0) {
		t.Errorf("crawl start page depth = %v (present: %v), want 0", depth, ok)
	}

	scrape := structured[map[string]any](t, callTool(t, &fakeRunner{lines: []string{line}}, "scrape", map[string]any{"url": "https://a.test/"}))
	if depth, ok := scrape["depth"]; ok {
		t.Errorf("scrape result has depth = %v, want no depth field", depth)
	}
}
