package extractors_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	md "github.com/JohannesKaufmann/html-to-markdown/v2"

	"github.com/Decodo/pobear/pkg/jobspec"
	"github.com/Decodo/pobear/services/core/internal/stage/extractors"
)

func TestMarkdownRun(t *testing.T) {
	cases := []struct {
		name string
		body string
		want string
	}{
		{name: "heading", body: "<h1>Hello</h1>", want: "# Hello"},
		{name: "paragraph", body: "<p>Hello world</p>", want: "Hello world"},
		{name: "bold", body: "<strong>bold</strong>", want: "**bold**"},
		{name: "italic", body: "<em>italic</em>", want: "*italic*"},
		{name: "link", body: `<a href="https://x.test">link</a>`, want: "[link](https://x.test)"},
		{name: "multi-block-joined-with-blank-line", body: "<h1>A</h1><p>B</p>", want: "# A\n\nB"},
		{name: "unordered-list", body: "<ul><li>one</li><li>two</li></ul>", want: "- one\n- two"},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m := extractors.Markdown{}
			results, err := m.Run(context.Background(), []byte(c.body), jobspec.Stage{Use: "markdown"})
			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if len(results) != 1 {
				t.Fatalf("expected exactly 1 result, got %d", len(results))
			}
			if results[0].Key != "markdown" {
				t.Errorf("key = %q, want \"markdown\"", results[0].Key)
			}
			if results[0].Value != c.want {
				t.Errorf("value = %v, want %q", results[0].Value, c.want)
			}
		})
	}
}

func TestMarkdownTagFilters(t *testing.T) {
	page := `<html><body><nav><a href="/">Home</a></nav>` +
		`<div class="post"><h2>First</h2><p>One</p><div class="promo">Buy now</div></div>` +
		`<div id="related"><p>Related</p></div>` +
		`<div class="post sponsored"><h2>Second</h2><p>Two</p></div>` +
		`<footer>Legal</footer></body></html>`

	cases := []struct {
		name    string
		body    string
		include []string
		exclude []string
		want    string
	}{
		{
			name:    "include one element",
			body:    page,
			include: []string{"#related"},
			want:    "Related",
		},
		{
			name:    "include several, in document order",
			body:    page,
			include: []string{"footer", ".post"},
			want:    "## First\n\nOne\n\nBuy now\n\n## Second\n\nTwo\n\nLegal",
		},
		{
			name:    "comma list matches the same as separate entries",
			body:    page,
			include: []string{"footer, .post"},
			want:    "## First\n\nOne\n\nBuy now\n\n## Second\n\nTwo\n\nLegal",
		},
		{
			name:    "nested match converted once",
			body:    page,
			include: []string{".promo", ".post"},
			want:    "## First\n\nOne\n\nBuy now\n\n## Second\n\nTwo",
		},
		{
			name:    "include matching nothing gives an empty string",
			body:    page,
			include: []string{"article"},
			want:    "",
		},
		{
			name:    "exclude only",
			body:    page,
			exclude: []string{"nav", "footer", ".promo", "#related"},
			want:    "## First\n\nOne\n\n## Second\n\nTwo",
		},
		{
			name:    "exclude inside an included element",
			body:    page,
			include: []string{".post"},
			exclude: []string{".promo"},
			want:    "## First\n\nOne\n\n## Second\n\nTwo",
		},
		{
			name:    "exclude drops an included element itself",
			body:    page,
			include: []string{".post"},
			exclude: []string{".sponsored"},
			want:    "## First\n\nOne\n\nBuy now",
		},
		{
			name:    "exclude drops an included element inside an excluded one",
			body:    page,
			include: []string{"h2"},
			exclude: []string{".sponsored"},
			want:    "## First",
		},
		{
			name:    "exclude body leaves nothing",
			body:    page,
			exclude: []string{"body"},
			want:    "",
		},
		{
			name:    "exclude matching nothing keeps the whole page",
			body:    page,
			exclude: []string{"article"},
			want:    "[Home](/)\n\n## First\n\nOne\n\nBuy now\n\nRelated\n\n## Second\n\nTwo\n\nLegal",
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			stage := jobspec.Stage{Use: "markdown", IncludeTags: c.include, ExcludeTags: c.exclude}
			results, err := extractors.Markdown{}.Run(context.Background(), []byte(c.body), stage)
			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if len(results) != 1 || results[0].Key != "markdown" {
				t.Fatalf("results = %+v, want one result keyed \"markdown\"", results)
			}
			if results[0].Value != c.want {
				t.Errorf("value = %q, want %q", results[0].Value, c.want)
			}
		})
	}
}

func TestMarkdownWithoutTagFiltersIsUnchanged(t *testing.T) {
	body := "<nav><a href=\"/\">Home</a></nav>\n<h1>Title</h1>\n<p>Text</p>\n"
	want, err := md.ConvertString(body)
	if err != nil {
		t.Fatal(err)
	}
	results, err := extractors.Markdown{}.Run(context.Background(), []byte(body), jobspec.Stage{Use: "markdown", IncludeTags: []string{}})
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if results[0].Value != want {
		t.Errorf("value = %q, want %q", results[0].Value, want)
	}
}

func TestMarkdownRejectsInvalidTagSelector(t *testing.T) {
	stage := jobspec.Stage{Use: "markdown", ExcludeTags: []string{"div["}}
	if _, err := (extractors.Markdown{}).Run(context.Background(), []byte("<p>x</p>"), stage); err == nil {
		t.Fatal("expected an error for an invalid selector, got nil")
	}
}

func TestMarkdownOnlyMainRun(t *testing.T) {
	cases := []struct {
		name string
		body string
		want string
	}{
		{
			name: "page furniture around and inside main",
			body: `<header><a href="/">Site</a></header>` +
				`<main><nav><a href="/a">A</a></nav><h1>Title</h1><p>Story</p>` +
				`<div id="onetrust-consent-sdk">We value your privacy</div></main><footer>Legal</footer>`,
			want: "# Title\n\nStory",
		},
		{
			name: "template and svg text",
			body: `<main><p>Story</p><template><p>Hidden</p></template><svg><text>Icon</text></svg></main>`,
			want: "Story",
		},
		{
			name: "image with alt text is readable",
			body: `<nav><a href="/m">Menu</a></nav><main><img src="/hero.jpg" alt="Harbour at dusk"></main><p>Outside paragraph</p>`,
			want: "![Harbour at dusk](/hero.jpg)",
		},
		{
			name: "empty body",
			body: "",
			want: "",
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := runMarkdownOnlyMain(t, c.body)
			if got != c.want {
				t.Errorf("value = %q, want %q", got, c.want)
			}
		})
	}
}

func TestMarkdownOnlyMainFallsBackToFullPage(t *testing.T) {
	cases := []struct {
		name string
		body string
	}{
		{
			name: "nothing readable in main",
			body: `<main><nav><a href="/a">Menu</a></nav></main><p>Outside</p>`,
		},
		{
			name: "image without alt text is not readable",
			body: `<nav><a href="/m">Menu</a></nav><main><img src="/hero.jpg"></main><p>Outside paragraph</p>`,
		},
		{
			name: "svg only",
			body: `<nav><a href="/m">Menu</a></nav><main><svg><text>Icon</text></svg></main><p>Outside paragraph</p>`,
		},
		{
			name: "whitespace only",
			body: "<nav><a href=\"/m\">Menu</a></nav><main>  \n\t </main><p>Outside paragraph</p>",
		},
		{
			name: "frameset page without body",
			body: `<html><head><title>Frames</title></head><frameset cols="50%,50%"><frame src="a.html"><frame src="b.html"></frameset></html>`,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			full, err := extractors.Markdown{}.Run(context.Background(), []byte(c.body), jobspec.Stage{Use: "markdown"})
			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if got := runMarkdownOnlyMain(t, c.body); got != full[0].Value {
				t.Errorf("value = %q, want the full-page markdown %q", got, full[0].Value)
			}
		})
	}
}

func TestMarkdownOnlyMainTagFilters(t *testing.T) {
	page := `<html><body><header><a href="/">Site</a></header>` +
		`<main><h1>Title</h1><p>Story</p><article><p>Embedded</p></article><div class="promo">Buy now</div></main>` +
		`<div class="post"><header><h2>Card</h2></header><p>Teaser</p>` +
		`<nav><a href="/next">Next</a></nav><div class="share">Share</div>` +
		`<script>track()</script><div id="onetrust-consent-sdk">We value your privacy</div></div>` +
		`<footer>Legal</footer></body></html>`

	cases := []struct {
		name    string
		body    string
		include []string
		exclude []string
		want    string
	}{
		{
			name:    "include replaces the main element pick",
			body:    page,
			include: []string{".post"},
			want:    "## Card\n\nTeaser",
		},
		{
			name:    "several includes, in document order",
			body:    page,
			include: []string{".post", "article"},
			want:    "Embedded\n\n## Card\n\nTeaser",
		},
		{
			name:    "include matching nothing gives an empty string, no fallback",
			body:    page,
			include: []string{".missing"},
			want:    "",
		},
		{
			name:    "include and exclude",
			body:    page,
			include: []string{".post"},
			exclude: []string{"header"},
			want:    "Teaser",
		},
		{
			name:    "exclude removes inside main, a protected article included",
			body:    page,
			exclude: []string{"article", ".promo"},
			want:    "# Title\n\nStory",
		},
		{
			name:    "exclude emptying main gives an empty string",
			body:    page,
			exclude: []string{"main > *"},
			want:    "",
		},
		{
			name:    "exclude an ancestor of main leaves nothing",
			body:    page,
			exclude: []string{"body"},
			want:    "",
		},
		{
			name:    "exclude an ancestor of an included element",
			body:    page,
			include: []string{".post p", "article"},
			exclude: []string{"main"},
			want:    "Teaser",
		},
		{
			name:    "fallback leaves out excluded elements",
			body:    `<nav><a href="/">Home</a></nav><main><img src="/x.png"></main><p>Outside</p><p class="ad">Advert</p>`,
			exclude: []string{".ad", "nav"},
			want:    "![](/x.png)\n\nOutside",
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			stage := jobspec.Stage{Use: "markdown-only-main", IncludeTags: c.include, ExcludeTags: c.exclude}
			results, err := extractors.MarkdownOnlyMain{}.Run(context.Background(), []byte(c.body), stage)
			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if len(results) != 1 || results[0].Key != "markdown-only-main" {
				t.Fatalf("results = %+v, want one result keyed \"markdown-only-main\"", results)
			}
			if results[0].Value != c.want {
				t.Errorf("value = %q, want %q", results[0].Value, c.want)
			}
		})
	}
}

func TestMarkdownOnlyMainRejectsInvalidTagSelector(t *testing.T) {
	for _, stage := range []jobspec.Stage{
		{Use: "markdown-only-main", IncludeTags: []string{"div["}},
		{Use: "markdown-only-main", ExcludeTags: []string{"div["}},
	} {
		if _, err := (extractors.MarkdownOnlyMain{}).Run(context.Background(), []byte("<main><p>x</p></main>"), stage); err == nil {
			t.Errorf("stage %+v: expected an error for an invalid selector, got nil", stage)
		}
	}
}

func TestMarkdownOnlyMainOnPages(t *testing.T) {
	cases := []struct {
		file string
		kept []string
		gone []string
	}{
		{
			file: "books-toscrape-home.html",
			kept: []string{"All products", "A Light in the Attic", "Only the Himalayas"},
			gone: []string{"We love being scraped!", "Historical Fiction"},
		},
		{
			file: "books-toscrape-product.html",
			kept: []string{"# A Light in the Attic", "Product Description", "£51.77"},
			gone: []string{"We love being scraped!", "[Poetry]("},
		},
		{
			file: "quotes-toscrape-home.html",
			kept: []string{"Albert Einstein", "Steve Martin"},
			gone: []string{"Next →", "Made with"},
		},
		{
			file: "docs.html",
			kept: []string{"# widget — Widget parser", "## Basic usage", `widget.load("example.wdg")`},
			gone: []string{"General index", "Table of Contents", "Previous topic", "Built with Sphinx"},
		},
		{
			file: "news-article.html",
			kept: []string{"# City opens new riverside park", "By Jane Reporter", "two kilometres", "open from 6 am", "Topics:"},
			gone: []string{"Business", "Share this story", "Related stories", "morning briefing", "Privacy policy"},
		},
		{
			file: "blog.html",
			kept: []string{"# Sourdough at home", "lid on"},
			gone: []string{"About us", "Buy our flour", "Popular recipes", "Terms of use", "We use cookies", "This website uses cookies"},
		},
	}

	for _, c := range cases {
		t.Run(c.file, func(t *testing.T) {
			body, err := os.ReadFile(filepath.Join("testdata", "pages", c.file))
			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			full, err := extractors.Markdown{}.Run(context.Background(), body, jobspec.Stage{Use: "markdown"})
			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			plain, ok := full[0].Value.(string)
			if !ok {
				t.Fatalf("plain markdown is %T, want string", full[0].Value)
			}
			onlyMain := runMarkdownOnlyMain(t, string(body))

			for _, s := range c.kept {
				if !strings.Contains(plain, s) || !strings.Contains(onlyMain, s) {
					t.Errorf("%q should be in both outputs", s)
				}
			}
			for _, s := range c.gone {
				if !strings.Contains(plain, s) {
					t.Errorf("%q is not in the plain markdown, so the check proves nothing", s)
				}
				if strings.Contains(onlyMain, s) {
					t.Errorf("%q should be removed", s)
				}
			}
			if len(onlyMain) >= len(plain) {
				t.Errorf("only-main output is %d chars, not shorter than %d", len(onlyMain), len(plain))
			}
			t.Logf("~%d -> ~%d tokens (chars/4)", len(plain)/4, len(onlyMain)/4)
		})
	}
}

func runMarkdownOnlyMain(t *testing.T, body string) string {
	t.Helper()
	results, err := extractors.MarkdownOnlyMain{}.Run(context.Background(), []byte(body), jobspec.Stage{Use: "markdown-only-main"})
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if len(results) != 1 {
		t.Fatalf("expected exactly 1 result, got %d", len(results))
	}
	if results[0].Key != "markdown-only-main" {
		t.Errorf("key = %q, want \"markdown-only-main\"", results[0].Key)
	}
	got, ok := results[0].Value.(string)
	if !ok {
		t.Fatalf("value is %T, want string", results[0].Value)
	}
	return got
}
