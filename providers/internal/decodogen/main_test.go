package main

import (
	"maps"
	"slices"
	"testing"

	"github.com/Decodo/pobear/pkg/provider"
)

const testIR = `{
  "version": "9.9.9",
  "apis": {"webScrapingApi": {"targets": {
    "universal": {"parameter_schema": {"properties": {
      "target": {"const": "universal"},
      "url": {"type": "string"},
      "headless": {"type": "string", "enum": ["html", "png"]},
      "proxy_pool": {"type": "string", "enum": ["standard", "premium"]},
      "geo": {"type": "string"},
      "markdown": {"type": "boolean"},
      "cookies": {"type": "object"},
      "successful_status_codes": {"type": "array", "items": {"type": "number"}}
    }}},
    "google": {"parameter_schema": {"properties": {
      "target": {"const": "google"},
      "url": {"type": "string"},
      "page_count": {"type": "number", "minimum": 1, "maximum": 10},
      "parse": {"type": "boolean"}
    }}},
    "reddit_post": {"parameter_schema": {"properties": {
      "target": {"const": "reddit_post"},
      "url": {"type": "string"}
    }}},
    "google_search": {"group": "Google", "parameter_schema": {"properties": {
      "target": {"const": "google_search"},
      "query": {"type": "string"},
      "geo": {"type": "string"}
    }}},
    "amazon_search": {"group": "Amazon", "parameter_schema": {"properties": {
      "target": {"const": "amazon_search"},
      "query": {"type": "string"},
      "geo": {"type": "string"}
    }}},
    "bing_search": {"group": "Bing", "parameter_schema": {"properties": {
      "target": {"const": "bing_search"},
      "query": {"type": "string"},
      "geo": {"type": "string"}
    }}},
    "walmart_product": {"parameter_schema": {"properties": {
      "target": {"const": "walmart_product"},
      "product_id": {"type": "string"},
      "parse": {"type": "boolean"}
    }}},
    "youtube_search": {"parameter_schema": {"properties": {
      "target": {"const": "youtube_search"},
      "query": {"type": "string"},
      "360": {"type": "boolean"}
    }}},
    "chatgpt": {"parameter_schema": {"properties": {
      "target": {"const": "chatgpt"},
      "prompt": {"type": "string"}
    }}}
  }}}
}`

func TestGenerateProducesValidManifest(t *testing.T) {
	out, err := generate([]byte(testIR))
	if err != nil {
		t.Fatal(err)
	}
	m, err := provider.Parse(out)
	if err != nil {
		t.Fatalf("generated manifest invalid: %v\n%s", err, out)
	}

	if m.Endpoint != endpoint || m.Auth.Type != "bearer" {
		t.Errorf("endpoint/auth = %s/%s", m.Endpoint, m.Auth.Type)
	}

	var names []string
	for _, tmpl := range m.Templates {
		names = append(names, tmpl.Name)
	}
	if want := []string{"universal", "amazon_search", "bing_search", "google", "google_search", "walmart_product", "youtube_search"}; !slices.Equal(names, want) {
		t.Fatalf("templates = %v, want %v (skipped and prompt targets dropped, default first)", names, want)
	}
	if !m.Templates[0].Default {
		t.Error("universal is not the default template")
	}

	universal := optionNames(m.Templates[0].Options)
	if want := []string{"render", "headless", "proxy_pool", "geo"}; !slices.Equal(universal, want) {
		t.Errorf("universal options = %v, want %v", universal, want)
	}
	if d := m.Templates[0].Options[1].Default; d != nil {
		t.Errorf("headless default = %v, want none", d)
	}
	if d := m.Templates[0].Options[2].Default; d != "premium" {
		t.Errorf("proxy_pool default = %v, want premium", d)
	}

	google, err := provider.ResolveTemplate(m, "google")
	if err != nil {
		t.Fatal(err)
	}
	pageCount := google.Options[0]
	if pageCount.Name != "page_count" || pageCount.Type != "int" || *pageCount.Min != 1 || *pageCount.Max != 10 {
		t.Errorf("page_count option = %+v", pageCount)
	}
}

func TestGenerateMapsRenderToHeadless(t *testing.T) {
	out, err := generate([]byte(testIR))
	if err != nil {
		t.Fatal(err)
	}
	m, err := provider.Parse(out)
	if err != nil {
		t.Fatal(err)
	}
	req := m.Templates[0].Request

	cases := []struct {
		name    string
		options map[string]any
		want    any
	}{
		{"neither set", map[string]any{}, nil},
		{"render", map[string]any{"render": true}, "html"},
		{"render false", map[string]any{"render": false}, nil},
		{"explicit headless wins", map[string]any{"render": true, "headless": "png"}, "png"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			body, _, err := provider.Render(req, provider.Vars{URL: "https://a.test"}, c.options)
			if err != nil {
				t.Fatal(err)
			}
			if got := body["headless"]; got != c.want {
				t.Errorf("headless = %v, want %v", got, c.want)
			}
			if _, ok := body["render"]; ok {
				t.Error("render must not be sent to the API")
			}
		})
	}
}

func TestGenerateDefaultsGeoAndWarnsWhenUnset(t *testing.T) {
	out, err := generate([]byte(testIR))
	if err != nil {
		t.Fatal(err)
	}
	m, err := provider.Parse(out)
	if err != nil {
		t.Fatalf("generated manifest invalid: %v\n%s", err, out)
	}
	if !slices.Contains(optionNames(m.Templates[0].Options), "geo") {
		t.Fatal("universal has no geo option")
	}

	for _, tmpl := range m.Templates {
		for _, opt := range tmpl.Options {
			wantWarn := opt.Name == "geo"
			if opt.WarnIfUnset != wantWarn {
				t.Errorf("%s.%s warnIfUnset = %v, want %v", tmpl.Name, opt.Name, opt.WarnIfUnset, wantWarn)
			}
		}
	}

	wantGeo := map[string]string{"universal": "us", "google_search": "us", "amazon_search": "10001", "bing_search": "United States"}
	gotGeo := map[string]any{}
	for _, tmpl := range m.Templates {
		for _, opt := range tmpl.Options {
			if opt.Name == "geo" {
				gotGeo[tmpl.Name] = opt.Default
			}
		}
	}
	if len(gotGeo) != len(wantGeo) {
		t.Errorf("templates with a geo option = %v, want %v", gotGeo, wantGeo)
	}
	for name, want := range wantGeo {
		if got := gotGeo[name]; got != want {
			t.Errorf("%s.geo default = %#v, want the string %q", name, got, want)
		}
	}
}

func TestGenerateQueryTemplates(t *testing.T) {
	out, err := generate([]byte(testIR))
	if err != nil {
		t.Fatal(err)
	}
	m, err := provider.Parse(out)
	if err != nil {
		t.Fatalf("generated manifest invalid: %v\n%s", err, out)
	}

	cases := []struct {
		template  string
		wantInput string
		options   map[string]any
		wantBody  map[string]any
	}{
		{"universal", provider.InputURL, nil, map[string]any{"target": "universal", "url": "https://a.test", "proxy_pool": "premium", "geo": "us"}},
		{"google_search", provider.InputQuery, nil, map[string]any{"target": "google_search", "query": "iphone 15", "geo": "us"}},
		{"amazon_search", provider.InputQuery, nil, map[string]any{"target": "amazon_search", "query": "iphone 15", "geo": "10001"}},
		{"walmart_product", provider.InputQuery, map[string]any{"parse": true}, map[string]any{"target": "walmart_product", "product_id": "iphone 15", "parse": true}},
		{"youtube_search", provider.InputQuery, map[string]any{"360": true}, map[string]any{"target": "youtube_search", "query": "iphone 15", "360": true}},
	}
	for _, c := range cases {
		t.Run(c.template, func(t *testing.T) {
			rt, err := provider.ResolveTemplate(m, c.template)
			if err != nil {
				t.Fatal(err)
			}
			if rt.Input != c.wantInput {
				t.Errorf("input = %q, want %q", rt.Input, c.wantInput)
			}
			vars := provider.Vars{URL: "https://a.test"}
			if rt.Input == provider.InputQuery {
				vars = provider.Vars{Query: "iphone 15"}
			}
			body, _, err := provider.Render(rt.Request, vars, provider.ApplyOptionDefaults(rt.Options, c.options))
			if err != nil {
				t.Fatal(err)
			}
			if !maps.Equal(body, c.wantBody) {
				t.Errorf("body = %v, want %v", body, c.wantBody)
			}
		})
	}
}

func TestGenerateRequiresUniversal(t *testing.T) {
	if _, err := generate([]byte(`{"version":"1.0.0","apis":{"webScrapingApi":{"targets":{}}}}`)); err == nil {
		t.Fatal("expected error for IR without a universal target")
	}
}

func optionNames(opts []provider.Option) []string {
	var names []string
	for _, o := range opts {
		names = append(names, o.Name)
	}
	return names
}
