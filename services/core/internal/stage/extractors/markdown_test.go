package extractors_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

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
