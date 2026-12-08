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
	out, err := md.ConvertString(string(body))
	if err != nil {
		return nil, err
	}
	return []Result{{Key: "markdown", Value: out}}, nil
}

type MarkdownOnlyMain struct{}

func (MarkdownOnlyMain) Run(ctx context.Context, body []byte, cfg jobspec.Stage) ([]Result, error) {
	doc, err := goquery.NewDocumentFromReader(bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	root := mainContent(doc)
	if root.Length() == 0 || !hasReadableContent(root) {
		out, err := md.ConvertString(string(body))
		if err != nil {
			return nil, err
		}
		return []Result{{Key: "markdown-only-main", Value: out}}, nil
	}
	converted, err := md.ConvertNode(root.Nodes[0])
	if err != nil {
		return nil, err
	}
	return []Result{{Key: "markdown-only-main", Value: string(converted)}}, nil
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
