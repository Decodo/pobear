package command_test

import (
	"strings"
	"testing"

	"github.com/Decodo/pobear/services/cli/internal/command"
)

func TestMapUnquoted(t *testing.T) {
	upper := strings.ToUpper
	tests := []struct {
		name string
		in   string
		want string
	}{
		{name: "empty", in: "", want: ""},
		{name: "no quotes", in: "scope must be", want: "SCOPE MUST BE"},
		{name: "one quoted value", in: `got "a --depth b" here`, want: `GOT "a --depth b" HERE`},
		{name: "several quoted values", in: `x "a" y "b" z`, want: `X "a" Y "b" Z`},
		{name: "escaped quote inside a value", in: `got "a\"b" end`, want: `GOT "a\"b" END`},
		{name: "escaped backslash at the end of a value", in: `got "a\\" end`, want: `GOT "a\\" END`},
		{name: "unclosed quote", in: `got "a b`, want: `GOT "a b`},
		{name: "value right after a flag", in: `--header "accept" dup`, want: `--HEADER "accept" DUP`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := command.MapUnquoted(tt.in, upper); got != tt.want {
				t.Errorf("MapUnquoted(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestMapUnquotedPassesPiecesBetweenQuotes(t *testing.T) {
	var pieces []string
	command.MapUnquoted(`--header "accept" duplicates "Accept"; end`, func(s string) string {
		pieces = append(pieces, s)
		return s
	})
	want := []string{"--header ", " duplicates ", "; end"}
	if strings.Join(pieces, "|") != strings.Join(want, "|") {
		t.Errorf("pieces = %q, want %q", pieces, want)
	}
}
