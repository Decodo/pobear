package wizard

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Decodo/pobear/services/core"
)

func TestBuildCrawlJobSpecLocal(t *testing.T) {
	s := newCrawlFormState()
	s.startingURL = "https://example.com"
	s.localConfigured = true

	spec, err := buildCrawlJobSpec(s, "")
	if err != nil {
		t.Fatalf("buildCrawlJobSpec: %v", err)
	}
	if spec.Source.Crawl == nil {
		t.Fatal("Source.Crawl = nil, want a crawl source")
	}
	if got := spec.Source.Crawl.Seeds; len(got) != 1 || got[0] != s.startingURL {
		t.Errorf("Source.Crawl.Seeds = %v, want [%q]", got, s.startingURL)
	}
	if spec.Source.Crawl.Depth != 1 {
		t.Errorf("Source.Crawl.Depth = %d, want 1 (the default)", spec.Source.Crawl.Depth)
	}
	if spec.Source.Crawl.MaxPages != 100 {
		t.Errorf("Source.Crawl.MaxPages = %d, want 100 (the default)", spec.Source.Crawl.MaxPages)
	}
	if spec.Source.Crawl.Scope != "same-host" {
		t.Errorf("Source.Crawl.Scope = %q, want \"same-host\" (the default)", spec.Source.Crawl.Scope)
	}
	if !spec.Source.Crawl.Sitemap {
		t.Error("Source.Crawl.Sitemap = false, want true (the default)")
	}
	if spec.Source.Crawl.Robots != "respect" {
		t.Errorf("Source.Crawl.Robots = %q, want \"respect\" (the default)", spec.Source.Crawl.Robots)
	}
	if spec.Fetch.Use != "local" {
		t.Errorf("Fetch.Use = %q, want \"local\"", spec.Fetch.Use)
	}
	if spec.Limits.RPS != 16 {
		t.Errorf("Limits.RPS = %d, want 16 (crawl's default differs from scrape's)", spec.Limits.RPS)
	}
	if len(spec.Stages) != 0 {
		t.Errorf("Stages = %v, want none for the default \"bare\" extract mode", spec.Stages)
	}
}

func TestBuildCrawlJobSpecSitemapAndRobots(t *testing.T) {
	s := newCrawlFormState()
	s.startingURL = "https://example.com"
	s.localConfigured = true
	s.sitemap = "true"
	s.robots = "ignore"

	spec, err := buildCrawlJobSpec(s, "")
	if err != nil {
		t.Fatalf("buildCrawlJobSpec: %v", err)
	}
	if !spec.Source.Crawl.Sitemap {
		t.Error("Source.Crawl.Sitemap = false, want true")
	}
	if spec.Source.Crawl.Robots != "ignore" {
		t.Errorf("Source.Crawl.Robots = %q, want \"ignore\"", spec.Source.Crawl.Robots)
	}
}

func TestBuildCrawlJobSpecProviderIncludesResolvedOptions(t *testing.T) {
	s := newCrawlFormState()
	s.startingURL = "https://example.com"
	s.providerName = "decodo"
	s.providerOptions = map[string]string{"headless": "png", "geo": "us"}

	spec, err := buildCrawlJobSpec(s, writeManifest(t, "decodo", flatOptionsManifest))
	if err != nil {
		t.Fatalf("buildCrawlJobSpec: %v", err)
	}
	if spec.Fetch.Use != "provider" || spec.Fetch.Name != "decodo" {
		t.Fatalf("Fetch = %+v, want use=provider name=decodo", spec.Fetch)
	}
	if got := spec.Fetch.Options["headless"]; got != "png" {
		t.Errorf(`Fetch.Options["headless"] = %v, want "png"`, got)
	}
	if got := spec.Fetch.Options["geo"]; got != "us" {
		t.Errorf(`Fetch.Options["geo"] = %v, want "us"`, got)
	}
}

func TestBuildCrawlJobSpecUnknownProviderErrors(t *testing.T) {
	s := newCrawlFormState()
	s.startingURL = "https://example.com"
	s.providerName = "nope"

	if _, err := buildCrawlJobSpec(s, t.TempDir()); err == nil {
		t.Fatal("buildCrawlJobSpec with an unknown provider = nil error, want one")
	}
}

func TestDoCrawlSaveWritesJobFile(t *testing.T) {
	t.Chdir(t.TempDir())

	s := newCrawlFormState()
	s.startingURL = "https://example.com"
	s.localConfigured = true

	status := doCrawlSave(s, "")
	if !strings.HasPrefix(status, "✓") {
		t.Fatalf("doCrawlSave status = %q, want success", status)
	}

	data, err := os.ReadFile(savedJobFilename)
	if err != nil {
		t.Fatalf("reading %s: %v", savedJobFilename, err)
	}
	if !strings.Contains(string(data), "https://example.com") {
		t.Errorf("%s doesn't contain the starting URL:\n%s", savedJobFilename, data)
	}
}

func TestDoCrawlSaveReportsBuildErrors(t *testing.T) {
	t.Chdir(t.TempDir())

	s := newCrawlFormState()
	s.startingURL = ""

	status := doCrawlSave(s, "")
	if !strings.HasPrefix(status, "✗") {
		t.Fatalf("doCrawlSave status = %q, want a failure", status)
	}
}

func TestDoCrawlRunAgainstLocalServer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintln(w, "<html><body><h1>hello</h1><p>Enough visible text on this test page to pass the near-empty page check.</p></body></html>")
	}))
	defer srv.Close()

	s := newCrawlFormState()
	s.startingURL = srv.URL
	s.localConfigured = true
	s.depth = "0"
	s.extract = "raw"

	status, rows := doCrawlRun(context.Background(), s, core.Paths{Providers: t.TempDir(), Credentials: filepath.Join(t.TempDir(), "credentials")}, nil)
	if !strings.HasPrefix(status, "✓") {
		t.Fatalf("doCrawlRun status = %q, want success", status)
	}
	if len(rows) != 1 {
		t.Fatalf("doCrawlRun rows = %v, want exactly 1 row", rows)
	}
}

const queryDefaultManifest = `
name: acme
endpoint: https://api.acme.test/scrape
auth: {type: bearer, credential: token}
templates:
  - name: search
    default: true
    input: query
    options: []
    request: {body: {query: "{{ .Query }}"}}
  - name: page
    options: []
    request: {body: {url: "{{ .URL }}"}}
  - name: google
    options: []
    request: {body: {url: "{{ .URL }}"}}
response: {body: "$.html"}
`

func TestBuildCrawlJobSpecSkipsAQueryDefaultTemplate(t *testing.T) {
	s := newCrawlFormState()
	s.startingURL = "https://example.com"
	s.providerName = "acme"

	spec, err := buildCrawlJobSpec(s, writeManifest(t, "acme", queryDefaultManifest))
	if err != nil {
		t.Fatalf("buildCrawlJobSpec: %v", err)
	}
	if spec.Fetch.Template != "page" {
		t.Errorf("Fetch.Template = %q, want page (the first template that takes a URL, as the crawl form shows)", spec.Fetch.Template)
	}
}
