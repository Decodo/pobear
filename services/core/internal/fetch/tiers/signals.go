package tiers

import (
	"bytes"
	_ "embed"
	"fmt"
	"mime"
	"net/http"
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

// contentType "" means unknown: the body is sniffed instead.
func (s blockSignals) emptyPage(status int, contentType string, body []byte) (visible int, empty bool) {
	if status != http.StatusOK {
		return 0, false
	}
	if len(bytes.TrimSpace(body)) == 0 {
		return 0, true
	}
	if !isHTML(contentType, body) {
		return 0, false
	}
	visible = visibleChars(body, s.MinVisibleChars)
	return visible, visible < s.MinVisibleChars
}

func isHTML(contentType string, body []byte) bool {
	if contentType == "" {
		contentType = http.DetectContentType(body)
	}
	mediaType, _, err := mime.ParseMediaType(contentType)
	if err != nil {
		return false
	}
	return mediaType == "text/html" || mediaType == "application/xhtml+xml"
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
				if unicode.IsSpace(r) {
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
