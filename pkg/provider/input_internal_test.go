package provider

import (
	"testing"
	"text/template"
)

func TestUsesVariable(t *testing.T) {
	cases := []struct {
		tmpl string
		want bool
	}{
		{`{{ .Query }}`, true},
		{`{{ $.Query }}`, true},
		{`prefix-{{ .Query }}-suffix`, true},
		{`{{ .Query | printf "%s" }}`, true},
		{`{{ printf "%s" .Query }}`, true},
		{`{{ (.Query) }}`, true},
		{`{{ if .Query }}x{{ end }}`, true},
		{`{{ if .Options.x }}{{ .Query }}{{ end }}`, true},
		{`{{ if .Options.x }}a{{ else }}{{ .Query }}{{ end }}`, true},
		{`{{ range .Options.list }}{{ $.Query }}{{ end }}`, true},
		{`{{ with .Options.x }}{{ else }}{{ .Query }}{{ end }}`, true},
		{`{{ $q := .Query }}{{ $q }}`, true},
		{`{{ .URL }}`, false},
		{`{{ .Options.Query }}`, false},
		{`{{ $.Options.Query }}`, false},
		{`Query`, false},
		{``, false},
	}
	for _, c := range cases {
		t.Run(c.tmpl, func(t *testing.T) {
			tmpl, err := template.New("").Parse(c.tmpl)
			if err != nil {
				t.Fatalf("parse %q: %v", c.tmpl, err)
			}
			if got := tmpl.Tree != nil && usesVariable(tmpl.Root, "Query"); got != c.want {
				t.Errorf("usesVariable(%q, Query) = %v, want %v", c.tmpl, got, c.want)
			}
		})
	}
}
