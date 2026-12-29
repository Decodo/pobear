package mcpserver

import (
	"errors"
	"slices"
	"testing"
)

func TestToolErrorNamesInputsNotFlags(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "proxy and provider",
			in:   "both --proxy and --provider are set -- add --ladder to escalate between them, or remove one",
			want: "both proxy and provider are set -- add ladder to escalate between them, or remove one",
		},
		{
			name: "a flag before punctuation",
			in:   "--browser can't be combined with steps in --ladder: name the browser in a step",
			want: "browser can't be combined with steps in ladder: name the browser in a step",
		},
		{
			name: "an example ladder",
			in:   "list the steps, e.g. --ladder=local,local+chrome",
			want: `list the steps, e.g. ladder=["local", "local+chrome"]`,
		},
		{
			name: "template suggestion",
			in:   `acme template "page" has no option "q" (did you mean --template search?)`,
			want: `acme template "page" has no option "q" (did you mean template search?)`,
		},
		{
			name: "header duplicate",
			in:   `--header "accept" duplicates "Accept"; header names are case-insensitive`,
			want: `headers "accept" duplicates "Accept"; header names are case-insensitive`,
		},
		{
			name: "query template",
			in:   `decodo template "amazon_search" takes a query: pass --query instead of a URL`,
			want: `decodo template "amazon_search" takes a query; scrape only takes URLs`,
		},
		{
			name: "pass --opt and --opt in one message",
			in:   `--opt needs --provider to be set; pass --opt geo=<value> to choose`,
			want: `options needs provider to be set; set options.geo to choose`,
		},
		{
			name: "provider option error passes through",
			in:   `acme option "device" must be one of desktop, mobile, got "--geo tablet"`,
			want: `acme option "device" must be one of desktop, mobile, got "--geo tablet"`,
		},
		{
			name: "ambiguous template names the input",
			in:   `acme has more than one template and none is marked default; --template is required`,
			want: `acme has more than one template and none is marked default; template is required`,
		},
		{
			name: "tag flags next to the crawl include and exclude flags",
			in:   `--include-tags needs --extract markdown or markdown-only-main; --include and --exclude are URL globs, --exclude-tags is not`,
			want: `includeTags needs extract markdown or markdown-only-main; include and exclude are URL globs, excludeTags is not`,
		},
		{
			name: "a flag name inside a quoted value is kept",
			in:   `acme has no option "a--css"; unknown template "amazn--proxy"`,
			want: `acme has no option "a--css"; unknown template "amazn--proxy"`,
		},
		{
			name: "a flag name followed by a space inside a quoted value is kept",
			in:   `acme has no option "x --css y"`,
			want: `acme has no option "x --css y"`,
		},
		{
			name: "a flag outside quotes is renamed while the same text inside them is kept",
			in:   `--header "--css x" duplicates "Accept"; header names are case-insensitive`,
			want: `headers "--css x" duplicates "Accept"; header names are case-insensitive`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := toolError(errors.New(tt.in)).Error(); got != tt.want {
				t.Errorf("toolError() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestToolWarningsNameOptionsNotFlags(t *testing.T) {
	got := toolWarnings([]string{
		`pobear: warning: no geo set for acme (template page), using "us"; pass --opt geo=<value> to choose`,
		`pobear: warning: no geo set for beta (template page), using "us"; pass --opt beta.geo=<value> to choose`,
	})

	want := []string{
		`pobear: warning: no geo set for acme (template page), using "us"; set options.geo to choose`,
		`pobear: warning: no geo set for beta (template page), using "us"; set providers.beta.options.geo to choose`,
	}
	if !slices.Equal(got, want) {
		t.Errorf("toolWarnings() = %q, want %q", got, want)
	}
}
