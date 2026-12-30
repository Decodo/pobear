package command

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Decodo/pobear/pkg/exitcode"
	"github.com/Decodo/pobear/pkg/jobspec"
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

func TestFlagErrorToCLIError(t *testing.T) {
	tests := []struct {
		name     string
		err      error
		wantCode int
		wantMsg  string
	}{
		{
			name:     "field in the table",
			err:      &jobspec.ValidationError{Field: "source.crawl.scope", Message: "`source.crawl.scope` must be one of `same-host`, `same-domain`, `any`, got \"x\""},
			wantCode: exitcode.UsageError,
			wantMsg:  `--scope must be one of same-host, same-domain, any, got "x"`,
		},
		{
			name:     "switch",
			err:      &jobspec.ValidationError{Field: "fetch.noRedirects", Message: "`fetch.noRedirects: true` can't be combined with a browser step in `fetch.ladder`; a browser always follows redirects"},
			wantCode: exitcode.UsageError,
			wantMsg:  "--no-redirects can't be combined with a browser step in --ladder; a browser always follows redirects",
		},
		{
			name:     "css field selector",
			err:      &jobspec.ValidationError{Field: "stages[1].fields.title", Message: "`stages[1].fields.title` is not a valid CSS selector: expected identifier, found [ instead"},
			wantCode: exitcode.UsageError,
			wantMsg:  `--css field "title" is not a valid CSS selector: expected identifier, found [ instead`,
		},
		{
			name:     "backtick inside the quoted value is kept",
			err:      &jobspec.ValidationError{Field: "source.crawl.include", Message: "`source.crawl.include` is not a valid `glob` pattern: \"[`\""},
			wantCode: exitcode.UsageError,
			wantMsg:  "--include is not a valid glob pattern: \"[`\"",
		},
		{
			name:     "a lone backtick from the CSS parser is kept",
			err:      &jobspec.ValidationError{Field: "fetch.expect", Message: "`fetch.expect` is not a valid CSS selector: expected identifier, found ` instead"},
			wantCode: exitcode.UsageError,
			wantMsg:  "--expect is not a valid CSS selector: expected identifier, found ` instead",
		},
		{
			name:     "field not in the table",
			err:      &jobspec.ValidationError{Field: "sink.path", Message: "`sink.path` is required"},
			wantCode: exitcode.UsageError,
			wantMsg:  "spec: `sink.path` is required",
		},
		{
			name:     "message that doesn't start with its field",
			err:      &jobspec.ValidationError{Field: "fetch.timeout", Message: "`fetch.use` is something else"},
			wantCode: exitcode.UsageError,
			wantMsg:  "spec: `fetch.use` is something else",
		},
		{
			name:     "not a validation error",
			err:      errors.New("boom"),
			wantCode: exitcode.Fatal,
			wantMsg:  "boom",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cerr := flagErrorToCLIError(tt.err)
			if cerr.code != tt.wantCode {
				t.Errorf("code = %d, want %d", cerr.code, tt.wantCode)
			}
			if cerr.message != tt.wantMsg {
				t.Errorf("message = %q, want %q", cerr.message, tt.wantMsg)
			}
		})
	}
}
