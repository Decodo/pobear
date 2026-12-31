package core

import (
	"slices"
	"testing"

	"github.com/Decodo/pobear/pkg/jobresult"
	"github.com/Decodo/pobear/pkg/jobspec"
)

func TestFeaturesTellBuiltInAndCustomProvidersApart(t *testing.T) {
	manifests := manifestLookup{{Name: "shipped"}, {Name: "mine", Custom: true}}
	step := func(name string) jobspec.Step { return jobspec.Step{Route: "provider", Provider: name} }
	tests := []struct {
		name  string
		fetch jobspec.Fetch
		want  []jobresult.Feature
	}{
		{name: "built-in", fetch: jobspec.Fetch{Use: "provider", Name: "shipped"}, want: []jobresult.Feature{"provider_builtin"}},
		{name: "custom", fetch: jobspec.Fetch{Use: "provider", Name: "mine"}, want: []jobresult.Feature{"provider_custom"}},
		{name: "unknown", fetch: jobspec.Fetch{Use: "provider", Name: "nope"}},
		{name: "both", fetch: jobspec.Fetch{Ladder: jobspec.Ladder{Steps: []jobspec.Step{step("shipped"), step("mine")}}},
			want: []jobresult.Feature{"ladder", "provider_builtin", "provider_custom"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := featuresOf(tt.fetch, manifests); !slices.Equal(got, tt.want) {
				t.Errorf("features = %v, want %v", got, tt.want)
			}
		})
	}
}
