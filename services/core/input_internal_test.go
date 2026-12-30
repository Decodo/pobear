package core

import (
	"testing"

	"github.com/Decodo/pobear/pkg/jobspec"
	"github.com/Decodo/pobear/pkg/provider"
)

func TestCheckTemplateInput(t *testing.T) {
	acme := &provider.Manifest{Name: "acme", Templates: []provider.Template{
		{Name: "page", Default: true},
		{Name: "search", Input: provider.InputQuery},
	}}
	flat := &provider.Manifest{Name: "flat", Input: provider.InputQuery}
	manifests := manifestLookup{acme, flat}

	urls := jobspec.Source{URLs: []string{"https://a.test"}}
	queries := jobspec.Source{Queries: []string{"iphone 15"}}
	crawl := jobspec.Source{Crawl: &jobspec.CrawlSource{Seeds: []string{"https://a.test"}}}

	cases := []struct {
		name        string
		source      jobspec.Source
		fetch       jobspec.Fetch
		wantField   string
		wantMessage string
	}{
		{name: "no provider", source: queries, fetch: jobspec.Fetch{Use: "local"}},
		{name: "unknown provider is left to the tier", source: queries, fetch: jobspec.Fetch{Use: "provider", Name: "nope"}},
		{name: "unknown template is left to the tier", source: queries, fetch: jobspec.Fetch{Use: "provider", Name: "acme", Template: "nope"}},
		{name: "urls with a url template", source: urls, fetch: jobspec.Fetch{Use: "provider", Name: "acme"}},
		{name: "queries with a query template", source: queries, fetch: jobspec.Fetch{Use: "provider", Name: "acme", Template: "search"}},
		{
			name: "queries with the default url template", source: queries, fetch: jobspec.Fetch{Use: "provider", Name: "acme"},
			wantField:   "fetch.template",
			wantMessage: "`source.queries` needs a provider template whose `input` is `query`; acme template `page` takes `url`",
		},
		{
			name: "urls with a query template", source: urls, fetch: jobspec.Fetch{Use: "provider", Name: "acme", Template: "search"},
			wantField:   "fetch.template",
			wantMessage: "`source.urls` needs a provider template whose `input` is `url`; acme template `search` takes `query`",
		},
		{
			name: "crawl with a query template", source: crawl, fetch: jobspec.Fetch{Use: "provider", Name: "acme", Template: "search"},
			wantField:   "fetch.template",
			wantMessage: "`source.crawl` needs a provider template whose `input` is `url`; acme template `search` takes `query`",
		},
		{
			name: "ladder up to a query template", source: urls, fetch: jobspec.Fetch{Use: "local", Ladder: jobspec.Ladder{Climb: true}, Name: "acme", Template: "search"},
			wantField:   "fetch.template",
			wantMessage: "`source.urls` needs a provider template whose `input` is `url`; acme template `search` takes `query`",
		},
		{
			name: "manifest without templates", source: urls, fetch: jobspec.Fetch{Use: "provider", Name: "flat"},
			wantField:   "fetch.name",
			wantMessage: "`source.urls` needs a provider template whose `input` is `url`; flat takes `query`",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			verr := checkTemplateInput(manifests, &jobspec.Spec{Source: c.source, Fetch: c.fetch})

			if c.wantField == "" {
				if verr != nil {
					t.Fatalf("got %v, want no error", verr)
				}
				return
			}
			if verr == nil {
				t.Fatalf("got no error, want %s: %s", c.wantField, c.wantMessage)
			}
			if verr.Field != c.wantField || verr.Message != c.wantMessage {
				t.Errorf("got %s: %s\nwant %s: %s", verr.Field, verr.Message, c.wantField, c.wantMessage)
			}
		})
	}
}
