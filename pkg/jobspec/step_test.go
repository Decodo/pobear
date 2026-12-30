package jobspec_test

import (
	"strings"
	"testing"

	"github.com/Decodo/pobear/pkg/jobspec"
)

func TestParseStep(t *testing.T) {
	tests := []struct {
		input string
		want  jobspec.Step
	}{
		{"local", jobspec.Step{Route: "local"}},
		{"proxy", jobspec.Step{Route: "proxy"}},
		{"local+chrome", jobspec.Step{Route: "local", Browser: "chrome"}},
		{"proxy+chrome-testing", jobspec.Step{Route: "proxy", Browser: "chrome-testing"}},
		{"provider", jobspec.Step{Route: "provider"}},
		{"provider+render", jobspec.Step{Route: "provider", Render: true}},
		{"provider+decodo", jobspec.Step{Route: "provider", Provider: "decodo"}},
		{"provider+decodo+render", jobspec.Step{Route: "provider", Provider: "decodo", Render: true}},
	}
	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got, err := jobspec.ParseStep(tt.input)
			if err != nil {
				t.Fatalf("ParseStep(%q) error = %v", tt.input, err)
			}
			if got != tt.want {
				t.Errorf("ParseStep(%q) = %+v, want %+v", tt.input, got, tt.want)
			}
			if got.String() != tt.input {
				t.Errorf("String() = %q, want %q", got.String(), tt.input)
			}
		})
	}
}

func TestParseStepErrors(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		wantErr string
	}{
		{"empty", "", "must start with local, proxy or provider"},
		{"unknown route", "chrome", "must start with local, proxy or provider"},
		{"wrong case", "Local", "must start with local, proxy or provider"},
		{"leading space", " local", "must start with local, proxy or provider"},
		{"no route", "+chrome", "must start with local, proxy or provider"},
		{"no browser", "local+", "has nothing after a `+`"},
		{"no provider name", "provider++render", "has nothing after a `+`"},
		{"two browsers", "local+chrome+camoucat", "only a browser after local"},
		{"render with a browser", "proxy+chrome+render", "only a browser after proxy"},
		{"headless", "provider+decodo+headless", "only a provider name and render"},
		{"two providers", "provider+decodo+acme+render", "only a provider name and render"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := jobspec.ParseStep(tt.input)
			if err == nil {
				t.Fatalf("ParseStep(%q) = %+v, want an error", tt.input, got)
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("ParseStep(%q) error = %q, want it to contain %q", tt.input, err, tt.wantErr)
			}
		})
	}
}
