package command

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestIsDirOut(t *testing.T) {
	if isDirOut("") {
		t.Error(`isDirOut("") = true, want false`)
	}

	notYetCreated := filepath.Join(t.TempDir(), "does-not-exist-yet") + string(os.PathSeparator)
	if !isDirOut(notYetCreated) {
		t.Errorf("isDirOut(%q) = false, want true (trailing separator signals directory intent)", notYetCreated)
	}

	existingDir := t.TempDir()
	if !isDirOut(existingDir) {
		t.Errorf("isDirOut(%q) = false, want true (already exists as a directory)", existingDir)
	}

	existingFile := filepath.Join(t.TempDir(), "a-file")
	if err := os.WriteFile(existingFile, []byte("x"), 0o600); err != nil {
		t.Fatalf("writing fixture: %v", err)
	}
	if isDirOut(existingFile) {
		t.Errorf("isDirOut(%q) = true, want false (already exists as a regular file)", existingFile)
	}

	notYetCreatedNoSlash := filepath.Join(t.TempDir(), "does-not-exist-yet-no-slash")
	if isDirOut(notYetCreatedNoSlash) {
		t.Errorf("isDirOut(%q) = true, want false (doesn't exist, no trailing separator)", notYetCreatedNoSlash)
	}
}

func TestExtractRawValue(t *testing.T) {
	if _, err := extractRawValue(map[string]any{}, "title"); err == nil {
		t.Fatal("expected an error when the field was never produced")
	}

	got, err := extractRawValue(map[string]any{"title": []any{"only one"}}, "title")
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if got != "only one" {
		t.Fatalf("got %q, want %q", got, "only one")
	}

	if _, err := extractRawValue(map[string]any{"title": []any{}}, "title"); err == nil {
		t.Fatal("expected an error for zero matches (ambiguous)")
	}
	if _, err := extractRawValue(map[string]any{"title": []any{"a", "b"}}, "title"); err == nil {
		t.Fatal("expected an error for 2+ matches (ambiguous)")
	}

	got, err = extractRawValue(map[string]any{"raw": "plain string"}, "raw")
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if got != "plain string" {
		t.Fatalf("got %q, want %q", got, "plain string")
	}
}

func TestSubjectFromFailureLine(t *testing.T) {
	tests := []struct {
		line      string
		wantURL   string
		wantQuery string
	}{
		{line: "https://a.test [http]: tiers: http status 404", wantURL: "https://a.test"},
		{line: "https://a.test: connection refused", wantURL: "https://a.test"},
		{line: "https://a.test", wantURL: "https://a.test"},
		{line: `"iphone 15" [http: status-500]: tiers: provider status 500`, wantQuery: "iphone 15"},
		{line: `"say \"hi\" now": tiers: timeout`, wantQuery: `say "hi" now`},
		{line: `"5253396052"`, wantQuery: "5253396052"},
		{line: `"unterminated [provider]: boom`, wantURL: `"unterminated`},
	}
	for _, tt := range tests {
		url, query := subjectFromFailureLine(tt.line)
		if url != tt.wantURL || query != tt.wantQuery {
			t.Errorf("subjectFromFailureLine(%q) = (%q, %q), want (%q, %q)", tt.line, url, query, tt.wantURL, tt.wantQuery)
		}
	}
}

func TestWriteDirOutputsQueryItems(t *testing.T) {
	tmpPath := filepath.Join(t.TempDir(), "out.ndjson")
	content := `{"query":"iphone 15","status":200,"body":"<p>results</p>"}
`
	if err := os.WriteFile(tmpPath, []byte(content), 0o600); err != nil {
		t.Fatalf("writing fixture: %v", err)
	}
	outDir := t.TempDir()
	failureLine := `"best headphones" [http: status-500]: tiers: provider status 500`

	entries, err := writeDirOutputs(tmpPath, outDir, false, "", []string{failureLine}, nil)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if err := writeDirIndex(outDir, entries); err != nil {
		t.Fatalf("writeDirIndex: %v", err)
	}

	got, err := os.ReadFile(filepath.Join(outDir, "index.json")) //nolint:gosec // outDir is t.TempDir(), not user-controlled input
	if err != nil {
		t.Fatalf("reading index.json: %v", err)
	}
	want := `[
  {
    "query": "iphone 15",
    "file": "0001.json",
    "succeeded": true,
    "status": 200
  },
  {
    "query": "best headphones",
    "succeeded": false,
    "error": "\"best headphones\" [http: status-500]: tiers: provider status 500"
  }
]
`
	if string(got) != want {
		t.Errorf("index.json =\n%s\nwant\n%s", got, want)
	}
}

func TestWriteDirOutputsBareQueryFieldErrorNamesTheQuery(t *testing.T) {
	tmpPath := filepath.Join(t.TempDir(), "out.ndjson")
	if err := os.WriteFile(tmpPath, []byte(`{"query":"iphone 15","status":200,"data":{}}`+"\n"), 0o600); err != nil {
		t.Fatalf("writing fixture: %v", err)
	}

	entries, err := writeDirOutputs(tmpPath, t.TempDir(), true, "price", nil, nil)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if len(entries) != 1 || entries[0].Query != "iphone 15" || entries[0].URL != "" {
		t.Fatalf("entries = %+v, want one entry with query iphone 15 and no url", entries)
	}
	if want := `"iphone 15": --bare: field "price" was not produced`; entries[0].Error != want {
		t.Errorf("Error = %q, want %q", entries[0].Error, want)
	}
}

func TestWriteDirOutputsJSONFormat(t *testing.T) {
	tmpPath := filepath.Join(t.TempDir(), "out.ndjson")
	content := `{"url":"https://a.test","status":200,"data":{"raw":"a"}}
{"url":"https://b.test","status":200,"data":{"raw":"b"}}
`
	if err := os.WriteFile(tmpPath, []byte(content), 0o600); err != nil {
		t.Fatalf("writing fixture: %v", err)
	}
	outDir := t.TempDir()

	entries, err := writeDirOutputs(tmpPath, outDir, false, "", nil, nil)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("got %d entries, want 2", len(entries))
	}
	if entries[0].URL != "https://a.test" || entries[0].File != "0001.json" || !entries[0].Succeeded || entries[0].Status != 200 {
		t.Errorf("entries[0] = %+v, want url=https://a.test file=0001.json succeeded=true status=200", entries[0])
	}
	if entries[1].File != "0002.json" {
		t.Errorf("entries[1].File = %q, want 0002.json", entries[1].File)
	}

	got, err := os.ReadFile(filepath.Join(outDir, "0001.json")) //nolint:gosec // outDir is t.TempDir(), not user-controlled input
	if err != nil {
		t.Fatalf("reading 0001.json: %v", err)
	}
	if string(got) != `{"url":"https://a.test","status":200,"data":{"raw":"a"}}` {
		t.Fatalf("0001.json content = %q, want the verbatim NDJSON line", got)
	}
}

func TestWriteDirOutputsRawFormatPerItemFailureDoesNotAbortOthers(t *testing.T) {
	tmpPath := filepath.Join(t.TempDir(), "out.ndjson")
	content := `{"url":"https://a.test","status":200,"data":{"title":["Hello"]}}
{"url":"https://b.test","status":200,"data":{}}
{"url":"https://c.test","status":200,"data":{"title":["World"]}}
`
	if err := os.WriteFile(tmpPath, []byte(content), 0o600); err != nil {
		t.Fatalf("writing fixture: %v", err)
	}
	outDir := t.TempDir()

	entries, err := writeDirOutputs(tmpPath, outDir, true, "title", nil, nil)
	if err != nil {
		t.Fatalf("expected writeDirOutputs itself to succeed even though one item's extraction failed, got %v", err)
	}
	if len(entries) != 3 {
		t.Fatalf("got %d entries, want 3", len(entries))
	}

	if !entries[0].Succeeded || entries[0].File != "0001.html" {
		t.Errorf("entries[0] = %+v, want succeeded with file 0001.html", entries[0])
	}
	if entries[1].Succeeded || entries[1].Error == "" {
		t.Errorf("entries[1] = %+v, want a failed entry (title field never produced) with a non-empty error, not aborting the whole batch", entries[1])
	}
	if entries[1].File != "" {
		t.Errorf("entries[1].File = %q, want empty (extraction failed, no file written)", entries[1].File)
	}
	// The 3rd item still gets its own file, numbered by NDJSON line
	// position, not by how many files were actually written so far.
	if !entries[2].Succeeded || entries[2].File != "0003.html" {
		t.Errorf("entries[2] = %+v, want succeeded with file 0003.html", entries[2])
	}

	if _, err := os.Stat(filepath.Join(outDir, "0002.html")); err == nil {
		t.Fatal("expected no 0002.html to have been written for the failed extraction")
	}
	got, err := os.ReadFile(filepath.Join(outDir, "0001.html")) //nolint:gosec // outDir is t.TempDir(), not user-controlled input
	if err != nil {
		t.Fatalf("reading 0001.html: %v", err)
	}
	if string(got) != "Hello" {
		t.Fatalf("0001.txt content = %q, want %q", got, "Hello")
	}
}

func TestWriteDirOutputsBareWithNoFieldUsesBody(t *testing.T) {
	tmpPath := filepath.Join(t.TempDir(), "out.ndjson")
	content := `{"url":"https://a.test","status":200,"body":"<h1>raw body</h1>","data":{}}
`
	if err := os.WriteFile(tmpPath, []byte(content), 0o600); err != nil {
		t.Fatalf("writing fixture: %v", err)
	}
	outDir := t.TempDir()

	entries, err := writeDirOutputs(tmpPath, outDir, true, "", nil, nil)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("got %d entries, want 1", len(entries))
	}
	if !entries[0].Succeeded || entries[0].File != "0001.html" {
		t.Errorf("entries[0] = %+v, want succeeded with file 0001.html", entries[0])
	}

	got, err := os.ReadFile(filepath.Join(outDir, "0001.html")) //nolint:gosec // outDir is t.TempDir(), not user-controlled input
	if err != nil {
		t.Fatalf("reading 0001.html: %v", err)
	}
	if string(got) != "<h1>raw body</h1>" {
		t.Fatalf("0001.html content = %q, want the fetched body verbatim", got)
	}
}

func TestWriteDirOutputsIncludesFailureLines(t *testing.T) {
	tmpPath := filepath.Join(t.TempDir(), "out.ndjson")
	content := `{"url":"https://a.test","status":200,"data":{"raw":"a"}}
`
	if err := os.WriteFile(tmpPath, []byte(content), 0o600); err != nil {
		t.Fatalf("writing fixture: %v", err)
	}
	outDir := t.TempDir()

	failureLine := `https://b.test [http]: tiers: http status 404`
	entries, err := writeDirOutputs(tmpPath, outDir, false, "", []string{failureLine}, nil)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("got %d entries, want 2 (1 succeeded + 1 failed)", len(entries))
	}
	failed := entries[1]
	if failed.Succeeded || failed.Skipped || failed.URL != "https://b.test" || failed.Error != failureLine {
		t.Errorf("failed entry = %+v, want url=https://b.test error=%q", failed, failureLine)
	}
}

func TestWriteDirOutputsIncludesSkippedLines(t *testing.T) {
	tmpPath := filepath.Join(t.TempDir(), "out.ndjson")
	content := `{"url":"https://a.test","status":200,"data":{"raw":"a"}}
`
	if err := os.WriteFile(tmpPath, []byte(content), 0o600); err != nil {
		t.Fatalf("writing fixture: %v", err)
	}
	outDir := t.TempDir()

	skippedLine := `https://b.test: disallowed by robots.txt`
	entries, err := writeDirOutputs(tmpPath, outDir, false, "", nil, []string{skippedLine})
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("got %d entries, want 2 (1 succeeded + 1 skipped)", len(entries))
	}
	skipped := entries[1]
	if skipped.Succeeded || !skipped.Skipped || skipped.URL != "https://b.test" || skipped.Error != skippedLine {
		t.Errorf("skipped entry = %+v, want url=https://b.test skipped=true error=%q", skipped, skippedLine)
	}
	if skipped.File != "" {
		t.Errorf("skipped entry File = %q, want empty (nothing written for a skipped URL)", skipped.File)
	}
}

func TestWriteDirIndexDoesNotEscapeHTML(t *testing.T) {
	outDir := t.TempDir()
	entries := []dirIndexEntry{{URL: "https://a.test", Succeeded: false, Error: "status 403: <h1>blocked</h1>"}}

	if err := writeDirIndex(outDir, entries); err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	got, err := os.ReadFile(filepath.Join(outDir, "index.json")) //nolint:gosec // outDir is t.TempDir(), not user-controlled input
	if err != nil {
		t.Fatalf("reading index.json: %v", err)
	}
	if !strings.Contains(string(got), "<h1>blocked</h1>") {
		t.Fatalf("index.json = %s, want the literal HTML, not escaped to \\u003c", got)
	}
}
