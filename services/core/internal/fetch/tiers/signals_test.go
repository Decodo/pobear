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
