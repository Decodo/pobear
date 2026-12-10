package command

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func writeListFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "list.txt")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("writing list file: %v", err)
	}
	return path
}

func TestResolveQueriesFile(t *testing.T) {
	tests := []struct {
		name    string
		content string
		want    []string
	}{
		{name: "plain", content: "iphone 15\n# note\n\n  best headphones  \n", want: []string{"iphone 15", "best headphones"}},
		{name: "BOM before a comment", content: "\ufeff# searches\niphone 15\nkettle\n", want: []string{"iphone 15", "kettle"}},
		{name: "BOM before a query", content: "\ufeffiphone 15\nkettle\n", want: []string{"iphone 15", "kettle"}},
		{name: "CRLF line endings", content: "\ufeffiphone 15\r\nkettle\r\n", want: []string{"iphone 15", "kettle"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, cerr := resolveQueries(nil, writeListFile(t, tt.content))
			if cerr != nil {
				t.Fatalf("resolveQueries: %v", cerr)
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("queries = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestResolveScrapeURLsFileWithBOM(t *testing.T) {
	got, cerr := resolveScrapeURLs(writeListFile(t, "\ufeffhttps://a.test\n# more\nhttps://b.test\n"))
	if cerr != nil {
		t.Fatalf("resolveScrapeURLs: %v", cerr)
	}
	if want := []string{"https://a.test", "https://b.test"}; !slices.Equal(got, want) {
		t.Errorf("urls = %q, want %q", got, want)
	}
}
