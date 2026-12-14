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
			name: "a flag name inside a quoted value is rewritten too",
			in:   `invalid --css "a--css"`,
			want: `invalid css "acss"`,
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
	got := toolWarnings([]string{`pobear: warning: no geo set for acme (template page), using "us"; pass --opt geo=<value> to choose`})

	want := []string{`pobear: warning: no geo set for acme (template page), using "us"; set options.geo to choose`}
	if !slices.Equal(got, want) {
		t.Errorf("toolWarnings() = %q, want %q", got, want)
	}
}
