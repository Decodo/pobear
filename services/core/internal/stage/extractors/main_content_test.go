package extractors

import (
	"strings"
	"testing"

	"github.com/PuerkitoBio/goquery"
)

func TestMainContent(t *testing.T) {
	cases := []struct {
		name string
		html string
		kept []string
		gone []string
	}{
		{
			name: "main wins over the page around it",
			html: `<nav>Site menu</nav><main><p>Story</p></main><footer>Legal</footer>`,
			kept: []string{"Story"},
			gone: []string{"Site menu", "Legal"},
		},
		{
			name: "role main",
			html: `<div>Top links</div><div role="main"><p>Story</p></div>`,
			kept: []string{"Story"},
			gone: []string{"Top links"},
		},
		{
			name: "single article",
			html: `<div>Promo</div><article><p>Story</p></article>`,
			kept: []string{"Story"},
			gone: []string{"Promo"},
		},
		{
			name: "several articles fall back to body and keep every article",
			html: `<nav>Site menu</nav><article>Book one</article><article>Book two</article>`,
			kept: []string{"Book one", "Book two"},
			gone: []string{"Site menu"},
		},
		{
			name: "no landmarks fall back to body without page header and footer",
			html: `<header>Site name</header><div><p>Story</p></div><footer>Legal</footer>`,
			kept: []string{"Story"},
			gone: []string{"Site name", "Legal"},
		},
		{
			name: "header and footer inside main are kept",
			html: `<main><header><h1>Title</h1></header><p>Story</p><footer>By Ann</footer></main>`,
			kept: []string{"Title", "Story", "By Ann"},
		},
		{
			name: "header inside an article is kept when the root is body",
			html: `<header>Site name</header><article><header>Title one</header></article><article><div class="header">Title two</div></article>`,
			kept: []string{"Title one", "Title two"},
			gone: []string{"Site name"},
		},
		{
			name: "class rules remove containers but not headings",
			html: `<main><div class="nav">Jump links</div><h2 class="nav">Section</h2><p>Story</p></main>`,
			kept: []string{"Section", "Story"},
			gone: []string{"Jump links"},
		},
		{
			name: "class rules match whole class names",
			html: `<main><div class="navbar-extra">Extra</div><div class="navbar">Bar</div></main>`,
			kept: []string{"Extra"},
			gone: []string{"Bar"},
		},
		{
			name: "furniture that contains content is kept",
			html: `<div class="sidebar"><article>Story one</article></div><article>Story two</article><div class="sidebar">Related</div>`,
			kept: []string{"Story one", "Story two"},
			gone: []string{"Related"},
		},
		{
			name: "landmark roles and aria labels",
			html: `<main><div role="navigation">Pager</div><ol aria-label="Breadcrumb"><li>Home</li></ol><p>Story</p></main>`,
			kept: []string{"Story"},
			gone: []string{"Pager", "Home"},
		},
		{
			name: "noise tags",
			html: `<main><p>Story</p><script>var s</script><style>p{}</style><noscript>Enable JS</noscript>` +
				`<template><p>Hidden</p></template><iframe>Frame</iframe><svg><text>Icon</text></svg></main>`,
			kept: []string{"Story"},
			gone: []string{"var s", "p{}", "Enable JS", "Hidden", "Frame", "Icon"},
		},
		{
			name: "consent banners on a page without main",
			html: `<div><p>Story</p></div><div id="onetrust-consent-sdk"><p>We value your privacy</p></div>` +
				`<div id="CybotCookiebotDialog">This website uses cookies</div>`,
			kept: []string{"Story"},
			gone: []string{"We value your privacy", "This website uses cookies"},
		},
		{
			name: "consent banner inside main",
			html: `<main><p>Story</p><div id="didomi-host">Agree and close</div></main>`,
			kept: []string{"Story"},
			gone: []string{"Agree and close"},
		},
		{
			name: "a page about cookies is kept",
			html: `<main><h1>Cookie recipes</h1><div class="cookie-recipe">Butter and sugar</div></main>`,
			kept: []string{"Cookie recipes", "Butter and sugar"},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			doc, err := goquery.NewDocumentFromReader(strings.NewReader(c.html))
			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			got := mainContent(doc).Text()
			for _, s := range c.kept {
				if !strings.Contains(got, s) {
					t.Errorf("%q missing from %q", s, got)
				}
			}
			for _, s := range c.gone {
				if strings.Contains(got, s) {
					t.Errorf("%q still in %q", s, got)
				}
			}
		})
	}
}
