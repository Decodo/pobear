package extractors

import (
	"bytes"
	"context"
	"strings"
	"unicode"

	md "github.com/JohannesKaufmann/html-to-markdown/v2"
	"github.com/PuerkitoBio/goquery"
	"github.com/andybalholm/cascadia"

	"github.com/Decodo/pobear/pkg/jobspec"
)

type Markdown struct{}

func (Markdown) Run(ctx context.Context, body []byte, cfg jobspec.Stage) ([]Result, error) {
	if len(cfg.IncludeTags) == 0 && len(cfg.ExcludeTags) == 0 {
		out, err := md.ConvertString(string(body))
		if err != nil {
			return nil, err
		}
		return []Result{{Key: "markdown", Value: out}}, nil
	}
	out, err := filteredMarkdown(body, cfg)
	if err != nil {
		return nil, err
	}
	return []Result{{Key: "markdown", Value: out}}, nil
}

func filteredMarkdown(body []byte, cfg jobspec.Stage) (string, error) {
	doc, err := goquery.NewDocumentFromReader(bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	roots := doc.Selection
	if len(cfg.IncludeTags) > 0 {
		if roots, err = includeRoots(doc, cfg.IncludeTags); err != nil {
			return "", err
		}
	}
	if roots, err = excludeTags(roots, cfg.ExcludeTags); err != nil {
		return "", err
	}
	return convertRoots(roots)
}

func convertRoots(roots *goquery.Selection) (string, error) {
	parts := make([]string, 0, roots.Length())
	for _, n := range roots.Nodes {
		out, err := md.ConvertNode(n)
		if err != nil {
			return "", err
		}
		if s := strings.TrimSpace(string(out)); s != "" {
			parts = append(parts, s)
		}
	}
	return strings.Join(parts, "\n\n"), nil
}

type MarkdownOnlyMain struct{}

func (MarkdownOnlyMain) Run(ctx context.Context, body []byte, cfg jobspec.Stage) ([]Result, error) {
	out, err := markdownOnlyMain(body, cfg)
	if err != nil {
		return nil, err
	}
	return []Result{{Key: "markdown-only-main", Value: out}}, nil
}

func markdownOnlyMain(body []byte, cfg jobspec.Stage) (string, error) {
	doc, err := goquery.NewDocumentFromReader(bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	roots, err := mainContent(doc, cfg.IncludeTags)
	if err != nil {
		return "", err
	}
	if len(cfg.IncludeTags) == 0 && (roots.Length() == 0 || !hasReadableContent(roots)) {
		if len(cfg.ExcludeTags) == 0 {
			return md.ConvertString(string(body))
		}
		return filteredMarkdown(body, jobspec.Stage{ExcludeTags: cfg.ExcludeTags})
	}
	if roots, err = excludeTags(roots, cfg.ExcludeTags); err != nil {
		return "", err
	}
	return convertRoots(roots)
}

var imagesWithAlt = cascadia.MustCompile(`img[alt][src]:not([src=""])`)

func hasReadableContent(root *goquery.Selection) bool {
	alts := root.FindMatcher(imagesWithAlt).Map(func(_ int, img *goquery.Selection) string {
		return img.AttrOr("alt", "")
	})
	return hasReadableText(root.Text() + " " + strings.Join(alts, " "))
}

func hasReadableText(s string) bool {
	return strings.ContainsFunc(s, func(r rune) bool {
		return unicode.IsLetter(r) || unicode.IsDigit(r)
	})
}
