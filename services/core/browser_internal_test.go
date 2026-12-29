package core

import (
	"errors"
	"fmt"
	"io/fs"
	"os/exec"
	"reflect"
	"strings"
	"testing"

	"github.com/Decodo/pobear/pkg/browser"
	"github.com/Decodo/pobear/pkg/jobspec"
	"github.com/Decodo/pobear/services/core/internal/fetch/tiers"
)

func TestNewDriver(t *testing.T) {
	cfg := jobspec.Fetch{Use: "proxy", Proxy: "http://p.test:8080"}
	tests := []struct {
		name     string
		manifest browser.Manifest
		want     tiers.Driver
	}{
		{
			name: "chromium",
			manifest: browser.Manifest{
				Name: "a", Executable: "/bin/a", Args: []string{"--x"}, Env: map[string]string{"K": "v"},
				UserAgentReplace: map[string]string{"b": "c"},
			},
			want: &tiers.CDPDriver{
				Executable: "/bin/a", Args: []string{"--x"}, Env: map[string]string{"K": "v"},
				UserAgentReplace: map[string]string{"b": "c"}, Proxy: cfg.Proxy,
			},
		},
		{
			name: "adapter",
			manifest: browser.Manifest{
				Name: "a", Command: []string{"./a"}, Env: map[string]string{"K": "v"},
				Settings: map[string]any{"os": "macos"}, Dir: "/browsers",
			},
			want: &tiers.ExecDriver{
				Command: []string{"./a"}, Env: map[string]string{"K": "v"},
				Settings: map[string]any{"os": "macos"}, Dir: "/browsers", Proxy: cfg.Proxy,
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := newDriver(&tt.manifest, cfg); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("newDriver() = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestBrowserStartError(t *testing.T) {
	notFound := fmt.Errorf("start: %w", exec.ErrNotFound)
	tests := []struct {
		name     string
		manifest browser.Manifest
		err      error
		want     string
	}{
		{name: "no Chrome", err: notFound, want: "needs Chrome or Chromium, and neither was found; install one and try again"},
		{name: "wrong executable", manifest: browser.Manifest{Executable: "/nope"}, err: fs.ErrNotExist, want: "didn't start: file does not exist"},
		{name: "missing adapter", manifest: browser.Manifest{Command: []string{"nope"}}, err: notFound, want: "didn't start: start:"},
		{name: "Chrome crashes", err: errors.New("boom"), want: "didn't start: boom"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := browserStartError(&tt.manifest, tt.err).Error(); !strings.Contains(got, tt.want) {
				t.Errorf("error %q, want it to contain %q", got, tt.want)
			}
		})
	}
}
