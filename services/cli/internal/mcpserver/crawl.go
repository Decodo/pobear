package mcpserver

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Decodo/pobear/pkg/jobresult"
	"github.com/Decodo/pobear/pkg/utils"
	"github.com/Decodo/pobear/services/cli/internal/command"
	"github.com/Decodo/pobear/services/cli/internal/jobgen"
)

const (
	defaultCrawlDepth       = 1
	defaultCrawlMaxPages    = 10
	defaultCrawlMaxChars    = 2000
	defaultCrawlMaxDuration = "2m"
	defaultCrawlScope       = "same-host"
)

var crawlTool = &mcp.Tool{
	Name: "crawl",
	Description: "Crawl a site from one start URL, following links, and return each page's content as markdown " +
		"(main content only by default). Stays on the same host and respects robots.txt unless told otherwise. " +
		"Every page reports its HTTP status and the fetch tier that served it; a blocked or failed page has ok=false, " +
		"the tier that was tried, the block reason and the error. Content is cut at maxChars per page. " +
		"Use the scrape tool for a single page. " +
		renderHint,
	InputSchema: inputSchema[CrawlInput](),
}

type CrawlInput struct {
	URL string `json:"url" jsonschema:"absolute http or https URL to start from"`
	FetchInput
	Depth        int      `json:"depth,omitempty" jsonschema:"how many links deep to follow from the start page (default 1)"`
	MaxPages     int      `json:"maxPages,omitempty" jsonschema:"stop after fetching this many pages (default 10)"`
	MaxChars     int      `json:"maxChars,omitempty" jsonschema:"cut each page's markdown or body after this many characters and mark it truncated (default 2000)"`
	MaxDuration  string   `json:"maxDuration,omitempty" jsonschema:"stop the whole crawl after this long, e.g. 90s (default 2m)"`
	Scope        string   `json:"scope,omitempty" jsonschema:"which links to follow: same-host (default), same-domain or any"`
	Include      []string `json:"include,omitempty" jsonschema:"only follow links matching one of these globs"`
	Exclude      []string `json:"exclude,omitempty" jsonschema:"never follow links matching these globs; wins over include"`
	Sitemap      bool     `json:"sitemap,omitempty" jsonschema:"also start from the site's /sitemap.xml"`
	IgnoreRobots bool     `json:"ignoreRobots,omitempty" jsonschema:"ignore robots.txt"`
}

type CrawlOutput struct {
	Pages     []CrawledPage `json:"pages"`
	Succeeded int           `json:"succeeded"`
	Failed    int           `json:"failed"`
	Skipped   int           `json:"skipped"`
	Warnings  []string      `json:"warnings,omitempty"`
}

func crawlHandler(jobs *command.Jobs) mcp.ToolHandlerFor[CrawlInput, CrawlOutput] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in CrawlInput) (*mcp.CallToolResult, CrawlOutput, error) {
		if !utils.IsAbsoluteHTTPURL(in.URL) {
			return nil, CrawlOutput{}, fmt.Errorf("url must be an absolute http or https URL, got %q", in.URL)
		}
		params, err := in.params(command.DefaultCrawlParams())
		if err != nil {
			return nil, CrawlOutput{}, err
		}
		spec, warnings, err := jobs.CrawlSpec(params, in.URL, in.crawl(), false)
		if err != nil {
			return nil, CrawlOutput{}, toolError(err)
		}
		records, result, err := jobs.Collect(ctx, spec)
		if err != nil {
			return nil, CrawlOutput{}, toolError(err)
		}
		return nil, CrawlOutput{
			Pages:     crawledPages(params.Extract, cmp.Or(in.MaxChars, defaultCrawlMaxChars), records, result),
			Succeeded: result.Succeeded, Failed: result.Failed, Skipped: result.Skipped,
			Warnings: toolWarnings(warnings),
		}, nil
	}
}

func (in CrawlInput) crawl() jobgen.CrawlInput {
	robots := "respect"
	if in.IgnoreRobots {
		robots = "ignore"
	}
	maxPages := cmp.Or(in.MaxPages, defaultCrawlMaxPages)
	return jobgen.CrawlInput{
		Depth: cmp.Or(in.Depth, defaultCrawlDepth), MaxPages: &maxPages,
		MaxDuration: cmp.Or(in.MaxDuration, defaultCrawlMaxDuration), Scope: cmp.Or(in.Scope, defaultCrawlScope),
		Include: in.Include, Exclude: in.Exclude, Sitemap: in.Sitemap, Robots: robots,
	}
}

type CrawledPage struct {
	Page
	Depth int `json:"depth"`
}

func crawledPages(extract string, maxChars int, records []command.Record, result jobresult.Result) []CrawledPage {
	pages := make([]CrawledPage, 0, len(records)+result.Failed)
	for _, r := range records {
		pages = append(pages, CrawledPage{Page: recordPage(r, extract, maxChars), Depth: r.Depth})
	}
	slices.SortFunc(pages, byDepthThenURL)

	var failed []CrawledPage
	for _, item := range result.Items {
		if item.Outcome == jobresult.Failed {
			failed = append(failed, CrawledPage{Page: failedPage(item), Depth: item.Depth})
		}
	}
	slices.SortFunc(failed, byDepthThenURL)
	return append(pages, failed...)
}

func byDepthThenURL(a, b CrawledPage) int {
	return cmp.Or(cmp.Compare(a.Depth, b.Depth), strings.Compare(a.URL, b.URL))
}
