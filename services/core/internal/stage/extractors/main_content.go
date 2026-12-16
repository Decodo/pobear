package extractors

import (
	"strings"

	"github.com/PuerkitoBio/goquery"
	"github.com/andybalholm/cascadia"
)

var (
	noiseTags           = cascadia.MustCompile("script, style, noscript, template, iframe, svg")
	mainLandmarks       = cascadia.MustCompile(`main, [role="main"]`)
	articleTag          = cascadia.MustCompile("article")
	bodyTag             = cascadia.MustCompile("body")
	contentMarkers      = cascadia.MustCompile(`main, [role="main"], article`)
	furnitureContainers = cascadia.MustCompile("div, section, ul, ol, dl, form, table, menu, a, button, span")
)

type furnitureRule struct {
	match             goquery.Matcher
	containerOnly     bool
	keepInsideContent bool
}

// Class and id rules are containerOnly: they remove containers, links and buttons,
// never headings or paragraphs, so an <h2 class="nav"> survives.
var furnitureRules = []furnitureRule{
	{
		match:             cascadia.MustCompile(`header, footer, aside, [role="banner"], [role="contentinfo"], [role="complementary"]`),
		keepInsideContent: true,
	},
	{
		match: cascadia.MustCompile(`nav, [role="navigation"]`),
	},
	{
		match:             cascadia.MustCompile(".header, #header, .footer, #footer"),
		containerOnly:     true,
		keepInsideContent: true,
	},
	{
		match: cascadia.MustCompile(strings.Join([]string{
			".menu", "#menu", ".navbar", "#navbar", ".nav", "#nav", ".navigation", "#navigation",
			".site-header", ".site-footer", ".topbar", ".top-bar",
			".sidebar", "#sidebar", ".side-bar", ".aside",
			".breadcrumb", ".breadcrumbs", "#breadcrumbs", `[aria-label="breadcrumb" i]`,
			".modal", "#modal", ".popup", "#popup", ".overlay", ".lightbox",
			".ad", ".ads", ".advert", ".advertisement", "#ad", ".ad-container", ".ad-slot", `[id^="div-gpt-ad"]`,
			".social", ".social-media", ".social-links", "#social",
			".share", "#share", ".share-buttons", ".sharing",
			".cookie", "#cookie", ".cookie-banner", "#cookie-banner", ".cookie-consent", `[aria-label="Cookie consent" i]`,
			".newsletter", "#newsletter", ".newsletter-signup", ".subscribe-box",
		}, ", ")),
		containerOnly: true,
	},
}

func mainContent(doc *goquery.Document, include []string) (*goquery.Selection, error) {
	doc.FindMatcher(noiseTags).Remove()
	doc.FindMatcher(consentBanners).Remove()
	if len(include) == 0 {
		root := pickMainRoot(doc)
		removeFurniture(root, false)
		return root, nil
	}
	roots, err := includeRoots(doc, include)
	if err != nil {
		return nil, err
	}
	removeFurniture(roots, true)
	return roots, nil
}

func pickMainRoot(doc *goquery.Document) *goquery.Selection {
	if landmark := doc.FindMatcher(mainLandmarks).First(); landmark.Length() > 0 {
		return landmark
	}
	if articles := doc.FindMatcher(articleTag); articles.Length() == 1 {
		return articles
	}
	return doc.FindMatcher(bodyTag).First()
}

func removeFurniture(root *goquery.Selection, rootIsContent bool) {
	for _, rule := range furnitureRules {
		found := root.FindMatcher(rule.match)
		if rule.containerOnly {
			found = found.FilterMatcher(furnitureContainers)
		}
		found.FilterFunction(func(_ int, s *goquery.Selection) bool {
			// Never remove the content itself or anything that contains it.
			if s.IsMatcher(contentMarkers) || s.FindMatcher(contentMarkers).Length() > 0 {
				return false
			}
			if rule.keepInsideContent && (rootIsContent || s.ParentsMatcher(contentMarkers).Length() > 0) {
				return false
			}
			return true
		}).Remove()
	}
}
