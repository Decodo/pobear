package tiers

import (
	"strings"
	"testing"
)

func TestEmbeddedBlockSignalsLoad(t *testing.T) {
	s, err := loadBlockSignals(blockSignalsYAML)
	if err != nil {
		t.Fatalf("embedded block_signals.yaml: %v", err)
	}
	if len(s.BlockPages) == 0 {
		t.Error("embedded block_signals.yaml has no blockPages")
	}
}

func TestLoadBlockSignalsRejects(t *testing.T) {
	cases := []struct {
		name    string
		yaml    string
		wantErr string
	}{
		{
			name:    "unknown top-level key",
			yaml:    "blockPage:\n  - vendor: x\n    contains: y\n",
			wantErr: "field blockPage not found",
		},
		{
			name:    "unknown marker key",
			yaml:    "blockPages:\n  - vendor: x\n    contain: y\n",
			wantErr: "field contain not found",
		},
		{
			name:    "empty vendor",
			yaml:    "minVisibleChars: 50\nblockPages:\n  - contains: y\n",
			wantErr: "blockPages[0]: vendor is empty",
		},
		{
			name:    "empty contains",
			yaml:    "minVisibleChars: 50\nblockPages:\n  - vendor: x\n    contains: \"\"\n",
			wantErr: "blockPages[0] (x): contains is empty",
		},
		{
			name:    "missing minVisibleChars",
			yaml:    "blockPages:\n  - vendor: x\n    contains: y\n",
			wantErr: "minVisibleChars must be > 0, got 0",
		},
		{
			name:    "challenge header without value",
			yaml:    "minVisibleChars: 50\nchallengeHeaders:\n  - vendor: x\n    name: y\n",
			wantErr: "challengeHeaders[0]: vendor, name and value are required",
		},
		{
			name:    "vendor cookie without prefix",
			yaml:    "minVisibleChars: 50\nvendorCookies:\n  - vendor: x\n",
			wantErr: "vendorCookies[0]: vendor and prefix are required",
		},
		{
			name:    "not yaml",
			yaml:    "blockPages: [",
			wantErr: "block signals:",
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := loadBlockSignals([]byte(c.yaml))
			if err == nil {
				t.Fatal("expected an error, got nil")
			}
			if !strings.Contains(err.Error(), c.wantErr) {
				t.Errorf("error = %q, want it to contain %q", err, c.wantErr)
			}
		})
	}
}

func TestVisibleChars(t *testing.T) {
	cases := []struct {
		name  string
		body  string
		limit int
		want  int
	}{
		{name: "empty", body: "", limit: 50, want: 0},
		{name: "whitespace only", body: "  \n\t ", limit: 50, want: 0},
		{name: "head only", body: "<html><head><title>Just a moment...</title><script>var s = 'not shown'</script><style>p { color: red }</style></head><body></body></html>", limit: 50, want: 0},
		{name: "noscript", body: `<body><noscript>Please enable JavaScript to continue.</noscript><div id="root"></div></body>`, limit: 50, want: 0},
		{name: "template", body: "<template><p>hidden</p></template><p>shown</p>", limit: 50, want: 5},
		{name: "nested template", body: "<template><template>x</template>y</template>z", limit: 50, want: 1},
		{name: "unclosed noscript", body: "<noscript>text", limit: 50, want: 0},
		{name: "whitespace between words", body: "<p>a b\n c</p>", limit: 50, want: 3},
		{name: "entities", body: "<p>a&nbsp;b&amp;c</p>", limit: 50, want: 4},
		{name: "byte order mark", body: "\xEF\xBB\xBF<p>ab</p>", limit: 50, want: 2},
		{name: "runes not bytes", body: "<p>日本語のテキスト</p>", limit: 50, want: 8},
		{name: "stops at limit", body: "<p>" + strings.Repeat("a", 1000) + "</p>", limit: 50, want: 50},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := visibleChars([]byte(c.body), c.limit); got != c.want {
				t.Errorf("visibleChars = %d, want %d", got, c.want)
			}
		})
	}
}

func TestIsHTML(t *testing.T) {
	const shell = `<div id="root"></div><script>app()</script>`
	cases := []struct {
		name         string
		contentTypes []string
		body         string
		want         bool
	}{
		{name: "no type, plain shell", body: shell, want: true},
		{name: "no type, BOM first", body: "\xEF\xBB\xBF" + shell, want: true},
		{name: "no type, meta first", body: `<meta charset="utf-8">` + shell, want: true},
		{name: "no type, noscript first", body: `<noscript>Enable JavaScript</noscript>` + shell, want: true},
		{name: "no type, 600 newlines first", body: strings.Repeat("\n", 600) + shell, want: true},
		{name: "no type, doctype", body: "<!DOCTYPE html>" + shell, want: true},
		{name: "no type, comment", body: "<!-- nothing here -->", want: true},
		{name: "no type, json", body: `{"ok":true}`, want: false},
		{name: "no type, xml prolog", body: `<?xml version="1.0"?><r/>`, want: false},
		{name: "no type, plain text", body: "ok", want: false},
		{name: "no type, text starting with <", body: "< 5 apples", want: false},
		{name: "blank type is sniffed", contentTypes: []string{" "}, body: shell, want: true},
		{name: "text/html", contentTypes: []string{"text/html"}, body: "", want: true},
		{name: "upper case with charset", contentTypes: []string{"TEXT/HTML; Charset=UTF-8"}, body: "", want: true},
		{name: "xhtml", contentTypes: []string{"application/xhtml+xml"}, body: "", want: true},
		{name: "charset with no value", contentTypes: []string{"text/html; charset="}, body: "", want: true},
		{name: "charset with no semicolon", contentTypes: []string{"text/html charset=utf-8"}, body: "", want: true},
		{name: "repeated charset", contentTypes: []string{"text/html; charset=utf-8; charset=utf-8"}, body: "", want: true},
		{name: "doubled header, html second", contentTypes: []string{"text/plain", "text/html"}, body: shell, want: true},
		{name: "declared text/plain wins over an html body", contentTypes: []string{"text/plain"}, body: shell, want: false},
		{name: "json", contentTypes: []string{"application/json"}, body: "{}", want: false},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := isHTML(c.contentTypes, []byte(c.body)); got != c.want {
				t.Errorf("isHTML(%q, %q) = %v, want %v", c.contentTypes, c.body, got, c.want)
			}
		})
	}
}
