package mcpserver

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/Decodo/pobear/pkg/jobresult"
	"github.com/Decodo/pobear/services/cli/internal/command"
)

const defaultExtract = "markdown-only-main"

type FetchInput struct {
	Extract     string                   `json:"extract,omitempty" jsonschema:"what to return: markdown-only-main (default), markdown (whole page) or raw (the response body)"`
	CSS         map[string]string        `json:"css,omitempty" jsonschema:"extra fields to extract, as name to CSS selector; append @attr to take an attribute instead of the text"`
	IncludeTags []string                 `json:"includeTags,omitempty" jsonschema:"with markdown or markdown-only-main, convert only elements matching these CSS selectors"`
	ExcludeTags []string                 `json:"excludeTags,omitempty" jsonschema:"with markdown or markdown-only-main, leave out elements matching these CSS selectors"`
	Ladder      LadderInput              `json:"ladder,omitzero" jsonschema:"on a block, rate limit or timeout, move on to the next way of fetching. true: local, then proxy, then provider, whichever are set. Or list your own steps in order, e.g. [\"local\", \"local+chrome\", \"provider+decodo+render\"]: local or proxy, optionally with +<browser>; provider+<name>, optionally with +render"`
	Proxy       string                   `json:"proxy,omitempty" jsonschema:"proxy URL to fetch through"`
	Provider    string                   `json:"provider,omitempty" jsonschema:"name of an installed scraping provider to fetch through"`
	Template    string                   `json:"template,omitempty" jsonschema:"provider template to use; not with a list of steps in ladder"`
	Providers   map[string]ProviderInput `json:"providers,omitempty" jsonschema:"options for each provider named in the ladder steps, by provider name; needed when the steps use several providers"`
	Render      bool                     `json:"render,omitempty" jsonschema:"run the page's JavaScript: in the locally installed Chrome, or by the provider when provider is set"`
	Browser     string                   `json:"browser,omitempty" jsonschema:"load the page in this installed browser, e.g. chrome; can't be combined with provider or ladder: name the browser in a ladder step instead"`
	Geo         string                   `json:"geo,omitempty" jsonschema:"ask the provider for this geo location"`
	Options     map[string]string        `json:"options,omitempty" jsonschema:"extra fetch options, passed to the provider"`
	Headers     map[string]string        `json:"headers,omitempty" jsonschema:"extra request headers"`
	Expect      string                   `json:"expect,omitempty" jsonschema:"CSS selector the page must match; otherwise it counts as blocked. With a browser, wait for it until the timeout"`
	Timeout     string                   `json:"timeout,omitempty" jsonschema:"per-request timeout, e.g. 30s (default 30s)"`
}

func (in FetchInput) params(p command.JobParams) (command.JobParams, error) {
	var err error
	if p.CSS, err = pairs("css", in.CSS, "=", "="); err != nil {
		return p, err
	}
	if p.Opts, err = pairs("options", in.Options, "=", "="); err != nil {
		return p, err
	}
	if p.Headers, err = pairs("headers", in.Headers, ":", ": "); err != nil {
		return p, err
	}
	p.Extract = cmp.Or(in.Extract, defaultExtract)
	p.IncludeTags, p.ExcludeTags = in.IncludeTags, in.ExcludeTags
	p.Proxy, p.Provider, p.Template = in.Proxy, in.Provider, in.Template
	p.Render, p.Geo = in.Render, in.Geo
	p.Browser, p.BrowserSet = in.Browser, in.Browser != ""
	p.Expect, p.ExpectSet = in.Expect, in.Expect != ""
	p.Timeout = cmp.Or(in.Timeout, p.Timeout)
	err = in.ladder(&p)
	return p, err
}

func pairs(field string, m map[string]string, cut, sep string) ([]string, error) {
	if len(m) == 0 {
		return nil, nil
	}
	out := make([]string, 0, len(m))
	for _, k := range slices.Sorted(maps.Keys(m)) {
		if strings.TrimSpace(k) == "" {
			return nil, fmt.Errorf("%s key can't be empty", field)
		}
		if strings.Contains(k, cut) {
			return nil, fmt.Errorf("%s key %q can't contain %q", field, k, cut)
		}
		out = append(out, k+sep+m[k])
	}
	return out, nil
}

type Page struct {
	URL         string              `json:"url"`
	FinalURL    string              `json:"finalUrl,omitempty"`
	ParentURL   string              `json:"parentUrl,omitempty"`
	OK          bool                `json:"ok"`
	Status      int                 `json:"status,omitempty"`
	Tier        string              `json:"tier,omitempty"`
	Step        string              `json:"step,omitempty"`
	BlockReason string              `json:"blockReason,omitempty"`
	Attempts    []jobresult.Attempt `json:"attempts,omitempty"`
	Markdown    string              `json:"markdown,omitempty"`
	Body        string              `json:"body,omitempty"`
	Truncated   bool                `json:"truncated,omitempty"`
	Data        map[string]any      `json:"data,omitempty"`
	Error       string              `json:"error,omitempty"`
	Kind        string              `json:"kind,omitempty"`
}

func recordPage(r command.Record, extract string, maxChars int) Page {
	p := Page{
		URL: r.URL, FinalURL: r.FinalURL, ParentURL: r.ParentURL, OK: true, Status: r.Status,
		Tier: r.Tier, Step: r.Step, BlockReason: r.BlockReason, Attempts: r.Attempts, Body: r.Body,
	}
	data := r.Data
	switch extract {
	case "markdown", "markdown-only-main":
		p.Markdown, _ = data[extract].(string)
		delete(data, extract)
	case "raw":
		p.Body, _ = data[extract].(string)
		delete(data, extract)
	}
	if len(data) > 0 {
		p.Data = data
	}

	var cutMarkdown, cutBody bool
	p.Markdown, cutMarkdown = truncate(p.Markdown, maxChars)
	p.Body, cutBody = truncate(p.Body, maxChars)
	p.Truncated = cutMarkdown || cutBody
	return p
}

func failedPage(item jobresult.Item) Page {
	return Page{
		URL: item.URL, ParentURL: item.ParentURL, Status: item.Status, Tier: item.Tier, Step: item.Step, BlockReason: item.Reason,
		Attempts: item.Attempts, Error: item.Err, Kind: string(item.Kind),
	}
}

func truncate(s string, maxChars int) (string, bool) {
	if len(s) <= maxChars {
		return s, false
	}
	n := 0
	for i := range s {
		if n == maxChars {
			return s[:i], true
		}
		n++
	}
	return s, false
}
