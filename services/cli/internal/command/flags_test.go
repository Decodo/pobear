package command

import (
	"testing"

	"github.com/Decodo/pobear/pkg/exitcode"
	"github.com/Decodo/pobear/pkg/provider"
)

func TestFindUnknownOptionReportsTheFirstByName(t *testing.T) {
	declared := []provider.Option{{Name: "render", Type: "bool"}}
	opts := map[string]string{"render": "true", "a": "1", "b": "1", "c": "1", "d": "1"}
	for range 20 {
		if got, _ := findUnknownOption(declared, opts); got != "a" {
			t.Fatalf("findUnknownOption() = %q, want %q", got, "a")
		}
	}
}

func TestResolveFetchUseLadderAlwaysStartsAtLocal(t *testing.T) {
	tests := []struct {
		name     string
		proxy    string
		provider string
	}{
		{"provider only", "", "acme"},
		{"proxy only", "http://p.test", ""},
		{"both proxy and provider", "http://p.test", "acme"},
		{"neither -- a harmless no-op ladder", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := JobParams{Proxy: tt.proxy, Provider: tt.provider, Ladder: true}
			got, err := resolveFetchUse(p)
			if err != nil {
				t.Fatalf("resolveFetchUse: %v", err)
			}
			if got != "local" {
				t.Errorf("fetchUse = %q, want %q", got, "local")
			}
		})
	}
}

func TestResolveFetchUseWithoutLadderIsUnchanged(t *testing.T) {
	tests := []struct {
		name     string
		proxy    string
		provider string
		want     string
	}{
		{"proxy only", "http://p.test", "", "proxy"},
		{"provider only", "", "acme", "provider"},
		{"neither", "", "", "local"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := JobParams{Proxy: tt.proxy, Provider: tt.provider}
			got, err := resolveFetchUse(p)
			if err != nil {
				t.Fatalf("resolveFetchUse: %v", err)
			}
			if got != tt.want {
				t.Errorf("fetchUse = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestResolveFetchUseBothWithoutLadderErrors(t *testing.T) {
	p := JobParams{Proxy: "http://p.test", Provider: "acme"}
	_, err := resolveFetchUse(p)
	if err == nil {
		t.Fatal("expected an error when both --proxy and --provider are set without --ladder")
	}
	if err.code != exitcode.UsageError {
		t.Errorf("exit code = %d, want %d", err.code, exitcode.UsageError)
	}
}
