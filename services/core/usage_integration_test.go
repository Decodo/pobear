package core_test

import (
	"fmt"
	"io"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Decodo/pobear/pkg/jobresult"
	"github.com/Decodo/pobear/pkg/jobspec"
	"github.com/Decodo/pobear/services/core"
)

func TestRunCountsAttemptsAndFeatures(t *testing.T) {
	type requests = map[jobresult.Request]int
	tests := []struct {
		name     string
		path     string
		fetch    string
		limits   string
		want     requests
		features []jobresult.Feature
		browser  bool
	}{
		{name: "one page", path: "/", fetch: `{use: local, expect: "#app"}`,
			want: requests{{Step: "local", Result: "success"}: 1}, features: []jobresult.Feature{"expect"}},
		{name: "retries", path: "/blocked", fetch: `{use: local}`, limits: "{retries: 2}",
			want: requests{{Step: "local", Result: "blocked"}: 2}},
		{name: "every step of a ladder", path: "/blocked", fetch: `{use: local, ladder: true, proxy: "{{site}}", name: beta}`,
			want:     requests{{Step: "local", Result: "blocked"}: 1, {Step: "proxy", Result: "blocked"}: 1, {Step: "provider", Result: "success"}: 1},
			features: []jobresult.Feature{"ladder", "provider_custom"}},
		{name: "two providers in a list", path: "/blocked", fetch: `{ladder: [provider+acme, provider+beta]}`,
			want:     requests{{Step: "provider", Result: "blocked"}: 1, {Step: "provider", Result: "success"}: 1},
			features: []jobresult.Feature{"ladder", "provider_custom"}},
		{name: "browser that can't start", path: "/", fetch: `{use: local, browser: broken}`,
			want: requests{}, features: []jobresult.Feature{"headless"}, browser: true},
		{name: "browser step that can't start", path: "/blocked", fetch: `{ladder: [local, local+broken]}`,
			want:     requests{{Step: "local", Result: "blocked"}: 1},
			features: []jobresult.Feature{"headless", "ladder"}, browser: true},
		{name: "missing credential", path: "/", fetch: `{use: provider, name: locked}`, limits: "{retries: 3}",
			want: requests{}, features: []jobresult.Feature{"provider_custom"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newStepsSite(t)
			s.write(t, s.paths.Browsers, "broken", "name: broken\ncommand: ["+filepath.Join("/bin", "sh")+", -c, exit 1]\n")
			limits := tt.limits
			if limits == "" {
				limits = "{retries: 1}"
			}
			spec := fmt.Sprintf("version: 1\nsource: {urls: [%q]}\nlimits: %s\nfetch: %s\n", s.url+tt.path, limits, strings.ReplaceAll(tt.fetch, "{{site}}", s.url))
			result, _, _ := core.New(s.paths, io.Discard).Run(t.Context(), []byte(spec), jobspec.ModePlain)

			got := result.Usage
			if !maps.Equal(got.Requests, tt.want) {
				t.Errorf("requests = %v, want %v", got.Requests, tt.want)
			}
			if !slices.Equal(got.Features, tt.features) {
				t.Errorf("features = %v, want %v", got.Features, tt.features)
			}
			if got.BrowserFailed != tt.browser {
				t.Errorf("browser failed = %v, want %v", got.BrowserFailed, tt.browser)
			}
		})
	}
}
