package tiers

import (
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"slices"
	"strings"
	"unicode"

	"golang.org/x/net/html"
	"gopkg.in/yaml.v3"
)

//go:embed block_signals.yaml
var blockSignalsYAML []byte

var signals = mustLoadBlockSignals(blockSignalsYAML)

type blockSignals struct {
	MinVisibleChars  int                   `yaml:"minVisibleChars"`
	ChallengeHeaders []challengeHeaderRule `yaml:"challengeHeaders"`
	VendorCookies    []vendorCookieRule    `yaml:"vendorCookies"`
	BlockPages       []blockPageMarker     `yaml:"blockPages"`
}

type challengeHeaderRule struct {
	Vendor string `yaml:"vendor"`
	Name   string `yaml:"name"`
	Value  string `yaml:"value"`
}

type vendorCookieRule struct {
	Vendor string `yaml:"vendor"`
	Prefix string `yaml:"prefix"`
}

type blockPageMarker struct {
	Vendor   string `yaml:"vendor"`
	Contains string `yaml:"contains"`
}

func loadBlockSignals(data []byte) (blockSignals, error) {
	var s blockSignals
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&s); err != nil {
		return blockSignals{}, fmt.Errorf("block signals: %w", err)
	}
	if s.MinVisibleChars <= 0 {
		return blockSignals{}, fmt.Errorf("block signals: minVisibleChars must be > 0, got %d", s.MinVisibleChars)
	}
	for i, h := range s.ChallengeHeaders {
		if h.Vendor == "" || h.Name == "" || h.Value == "" {
			return blockSignals{}, fmt.Errorf("block signals: challengeHeaders[%d]: vendor, name and value are required", i)
		}
	}
	for i, c := range s.VendorCookies {
		if c.Vendor == "" || c.Prefix == "" {
			return blockSignals{}, fmt.Errorf("block signals: vendorCookies[%d]: vendor and prefix are required", i)
		}
	}
	for i, m := range s.BlockPages {
		if m.Vendor == "" {
			return blockSignals{}, fmt.Errorf("block signals: blockPages[%d]: vendor is empty", i)
		}
		if m.Contains == "" {
			return blockSignals{}, fmt.Errorf("block signals: blockPages[%d] (%s): contains is empty", i, m.Vendor)
		}
	}
	return s, nil
}

func mustLoadBlockSignals(data []byte) blockSignals {
	s, err := loadBlockSignals(data)
	if err != nil {
		panic(err)
	}
	return s
}

func (s blockSignals) blockPage(body []byte) (vendor string, ok bool) {
	for _, m := range s.BlockPages {
		if bytes.Contains(body, []byte(m.Contains)) {
			return m.Vendor, true
		}
	}
	return "", false
}

func (s blockSignals) challengeHeader(header http.Header) (vendor string, ok bool) {
	for _, h := range s.ChallengeHeaders {
		for _, v := range header.Values(h.Name) {
			if strings.EqualFold(strings.TrimSpace(v), h.Value) {
				return h.Vendor, true
			}
		}
	}
	return "", false
}

func (s blockSignals) vendorCookie(header http.Header) (vendor string, ok bool) {
	for _, line := range header.Values("Set-Cookie") {
		cookie, err := http.ParseSetCookie(line)
		if err != nil {
			continue
		}
		for _, c := range s.VendorCookies {
			if strings.HasPrefix(cookie.Name, c.Prefix) {
				return c.Vendor, true
			}
		}
	}
	return "", false
}

// No non-blank contentTypes means unknown: the body is sniffed instead.
func (s blockSignals) emptyPage(status int, contentTypes []string, body []byte) (visible int, empty bool) {
	if status != http.StatusOK {
		return 0, false
	}
	if len(bytes.TrimSpace(body)) == 0 {
		return 0, true
	}
	if !isHTML(contentTypes, body) {
		return 0, false
	}
	visible = visibleChars(body, s.MinVisibleChars)
	return visible, visible < s.MinVisibleChars
}

func isHTML(contentTypes []string, body []byte) bool {
	declared := slices.DeleteFunc(slices.Clone(contentTypes), func(ct string) bool {
		return strings.TrimSpace(ct) == ""
	})
	if len(declared) == 0 {
		return sniffsAsHTML(body)
	}
	return slices.ContainsFunc(declared, func(ct string) bool {
		mt := mediaType(ct)
		return mt == "text/html" || mt == "application/xhtml+xml"
	})
}

func mediaType(contentType string) string {
	mt, _, err := mime.ParseMediaType(contentType)
	if err == nil || errors.Is(err, mime.ErrInvalidMediaParameter) {
		return mt
	}
	before, _, _ := strings.Cut(contentType, ";")
	fields := strings.Fields(before)
	if len(fields) == 0 {
		return ""
	}
	return strings.ToLower(fields[0])
}

var utf8BOM = []byte("\xEF\xBB\xBF")

func sniffsAsHTML(body []byte) bool {
	rest := bytes.TrimLeftFunc(bytes.TrimPrefix(body, utf8BOM), unicode.IsSpace)
	if strings.HasPrefix(http.DetectContentType(rest), "text/html") {
		return true
	}
	return len(rest) >= 2 && rest[0] == '<' && isASCIILetter(rest[1])
}

func isASCIILetter(b byte) bool {
	return ('a' <= b && b <= 'z') || ('A' <= b && b <= 'Z')
}

var hiddenTags = map[string]bool{
	"script":   true,
	"style":    true,
	"noscript": true,
	"template": true,
	"title":    true,
}

func visibleChars(body []byte, limit int) int {
	z := html.NewTokenizer(bytes.NewReader(body))
	hidden := 0
	n := 0
	for {
		switch z.Next() {
		case html.ErrorToken:
			return n
		case html.StartTagToken:
			if name, _ := z.TagName(); hiddenTags[string(name)] {
				hidden++
			}
		case html.EndTagToken:
			if name, _ := z.TagName(); hiddenTags[string(name)] && hidden > 0 {
				hidden--
			}
		case html.TextToken:
			if hidden > 0 {
				continue
			}
			for _, r := range string(z.Text()) {
				if unicode.IsSpace(r) || r == '\uFEFF' {
					continue
				}
				n++
				if n >= limit {
					return n
				}
			}
		}
	}
}
