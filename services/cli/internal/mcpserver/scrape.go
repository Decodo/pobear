package mcpserver

import (
	"cmp"
	"context"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Decodo/pobear/pkg/jobresult"
	"github.com/Decodo/pobear/pkg/utils"
	"github.com/Decodo/pobear/services/cli/internal/command"
)

const defaultScrapeMaxChars = 40000

const renderHint = "If the content is missing or the block reason is empty-page, the page may need JavaScript: retry with render=true, " +
	"and set expect to a selector of the content you want if it still comes back without it."

var scrapeTool = &mcp.Tool{
	Name: "scrape",
	Description: "Fetch one web page and return its content as markdown (main content only by default). " +
		"The result reports the HTTP status and the fetch tier that served the page (local, proxy or provider). " +
		"A blocked or failed page comes back with ok=false, the tier that was tried, the block reason and the error. " +
		"Set ladder to move on to another way of fetching when a page is blocked: true for local, then proxy, then provider, or a list of steps. " +
		renderHint,
	InputSchema: inputSchema[ScrapeInput](),
}

type ScrapeInput struct {
	URL string `json:"url" jsonschema:"absolute http or https URL of the page"`
	FetchInput
	MaxChars int `json:"maxChars,omitempty" jsonschema:"cut the markdown or body after this many characters and mark the page truncated (default 40000)"`
}

type ScrapeOutput struct {
	Page
	Warnings []string `json:"warnings,omitempty"`
}

func scrapeHandler(jobs *command.Jobs) mcp.ToolHandlerFor[ScrapeInput, ScrapeOutput] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in ScrapeInput) (*mcp.CallToolResult, ScrapeOutput, error) {
		if !utils.IsAbsoluteHTTPURL(in.URL) {
			return nil, ScrapeOutput{}, fmt.Errorf("url must be an absolute http or https URL, got %q", in.URL)
		}
		params, err := in.params(command.DefaultScrapeParams())
		if err != nil {
			return nil, ScrapeOutput{}, err
		}
		spec, warnings, err := jobs.ScrapeSpec(params, []string{in.URL}, nil)
		if err != nil {
			return nil, ScrapeOutput{}, toolError(err)
		}
		records, result, err := jobs.Collect(ctx, spec)
		if err != nil {
			return nil, ScrapeOutput{}, toolError(err)
		}
		maxChars := cmp.Or(in.MaxChars, defaultScrapeMaxChars)
		return nil, ScrapeOutput{Page: scrapedPage(in.URL, params.Extract, maxChars, records, result), Warnings: toolWarnings(warnings)}, nil
	}
}

func scrapedPage(url, extract string, maxChars int, records []command.Record, result jobresult.Result) Page {
	if len(records) > 0 {
		return recordPage(records[0], extract, maxChars)
	}
	for _, item := range result.Items {
		if item.Outcome == jobresult.Failed {
			return failedPage(item)
		}
	}
	msg := "no result for this URL"
	if len(result.Errors) > 0 {
		msg = strings.Join(result.Errors, "; ")
	}
	return Page{URL: url, Error: msg}
}
