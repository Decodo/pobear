package tiers

import (
	"bytes"
	"fmt"
	"net/http"

	"github.com/PuerkitoBio/goquery"
	"github.com/andybalholm/cascadia"

	"github.com/Decodo/pobear/pkg/fault"
)

func checkExpect(source string, status int, selector string, body []byte) (fault.Kind, string, error) {
	if status == http.StatusNoContent {
		return "", "", nil
	}
	sel, err := cascadia.Compile(selector)
	if err != nil {
		return "", "", fmt.Errorf("tiers: expect selector %q: %w", selector, err)
	}
	doc, err := goquery.NewDocumentFromReader(bytes.NewReader(body))
	if err != nil {
		return "", "", fmt.Errorf("tiers: parse body for expect selector: %w", err)
	}
	if doc.FindMatcher(sel).Length() > 0 {
		return "", "", nil
	}
	return fault.Blocked, "expect", fmt.Errorf("tiers: %s status %d: no element matches expect selector %q", source, status, selector)
}
