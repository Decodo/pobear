package extractors

import (
	"fmt"
	"strings"

	"github.com/PuerkitoBio/goquery"
	"github.com/andybalholm/cascadia"
)

func includeRoots(doc *goquery.Document, selectors []string) (*goquery.Selection, error) {
	m, err := cascadia.Compile(strings.Join(selectors, ", "))
	if err != nil {
		return nil, fmt.Errorf("invalid includeTags: %w", err)
	}
	return doc.FindMatcher(m).FilterFunction(func(_ int, s *goquery.Selection) bool {
		return s.ParentsMatcher(m).Length() == 0
	}), nil
}

func excludeTags(roots *goquery.Selection, selectors []string) (*goquery.Selection, error) {
	if len(selectors) == 0 {
		return roots, nil
	}
	m, err := cascadia.Compile(strings.Join(selectors, ", "))
	if err != nil {
		return nil, fmt.Errorf("invalid excludeTags: %w", err)
	}
	roots.FindMatcher(m).Remove()
	return roots.FilterFunction(func(_ int, s *goquery.Selection) bool {
		return !s.IsMatcher(m) && s.ParentsMatcher(m).Length() == 0
	}), nil
}
