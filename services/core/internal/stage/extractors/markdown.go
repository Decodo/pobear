package extractors

import (
	"bytes"
	"context"
	"strings"
	"unicode"

	md "github.com/JohannesKaufmann/html-to-markdown/v2"
	"github.com/PuerkitoBio/goquery"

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
	converted, err := md.ConvertNode(mainContent(doc).Nodes[0])
	if err != nil {
		return nil, err
	}
	out := string(converted)
	if !hasReadableText(out) {
		out, err = md.ConvertString(string(body))
		if err != nil {
			return nil, err
		}
	}
	return []Result{{Key: "markdown-only-main", Value: out}}, nil
}

func hasReadableText(s string) bool {
	return strings.ContainsFunc(s, func(r rune) bool {
		return unicode.IsLetter(r) || unicode.IsDigit(r)
	})
}
