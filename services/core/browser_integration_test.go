package core_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Decodo/pobear/pkg/fault"
	"github.com/Decodo/pobear/pkg/jobspec"
	"github.com/Decodo/pobear/services/core"
)

func jsPage(t *testing.T) (pageURL string, requests *atomic.Int64) {
	t.Helper()
	requests = &atomic.Int64{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, `<html><body><div id="app"></div><script>
document.getElementById("app").innerHTML = "<h1>Built by JavaScript</h1><p>`+strings.Repeat("Some visible text. ", 5)+`</p>";
</script></body></html>`)
	}))
	t.Cleanup(srv.Close)
	return srv.URL + "/", requests
}

func TestRunWithBrowserFailsBeforeFetching(t *testing.T) {
	pageURL, requests := jsPage(t)
	dir := t.TempDir()
	for name, manifest := range map[string]string{
		"adapter.yaml": "name: adapter\ncommand: [./missing]\n",
		"other.yaml":   "name: other\nexecutable: /nope/chrome\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(manifest), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	broken := t.TempDir()
	if err := os.WriteFile(filepath.Join(broken, "bad.yaml"), []byte("name: bad\nnonsense: 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name     string
		dir      string
		browser  string
		wantKind fault.Kind
		wantErr  string
	}{
		{name: "unknown name", dir: dir, browser: "crome", wantKind: fault.Spec, wantErr: "`fetch.browser` must be one of `chrome`, `adapter`, `other`, got \"crome\""},
		{name: "missing adapter", dir: dir, browser: "adapter", wantErr: "missing\" not found; check `command:`"},
		{name: "missing executable", dir: dir, browser: "other", wantErr: "browser \"other\" didn't start: "},
		{name: "broken manifest", dir: broken, browser: "chrome", wantErr: "load browser manifests: bad.yaml: "},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out := filepath.Join(t.TempDir(), "out.ndjson")
			spec := fmt.Sprintf("version: 1\nsource: {urls: [%q]}\nfetch: {use: local, browser: %s}\nsink: {use: ndjson, path: %q}\n", pageURL, tt.browser, out)
			svc := core.New(core.Paths{Providers: t.TempDir(), Browsers: tt.dir}, io.Discard)

			_, kind, err := svc.Run(t.Context(), []byte(spec), jobspec.ModePlain)

			if err == nil || !strings.Contains(err.Error(), tt.wantErr) || kind != tt.wantKind {
				t.Errorf("kind %q, err %v; want %q and an error with %q", kind, err, tt.wantKind, tt.wantErr)
			}
			if _, err := os.Stat(out); err == nil {
				t.Error("the output file was created")
			}
		})
	}
	if n := requests.Load(); n != 0 {
		t.Errorf("%d requests were sent, want none", n)
	}

	t.Run("jobs without a browser ignore the browsers folder", func(t *testing.T) {
		spec := fmt.Sprintf("version: 1\nsource: {urls: [%q]}\nfetch: {use: local, expect: script}\n", pageURL)
		svc := core.New(core.Paths{Providers: t.TempDir(), Browsers: broken}, io.Discard)
		result, _, err := svc.Run(t.Context(), []byte(spec), jobspec.ModePlain)
		if err != nil || result.Succeeded != 1 {
			t.Errorf("result %+v, err %v; want one page", result, err)
		}
	})
}

func TestRunWithBrowser(t *testing.T) {
	if testing.Short() {
		t.Skip("starts Chrome")
	}
	pageURL, _ := jsPage(t)
	var stdout bytes.Buffer
	spec := fmt.Sprintf("version: 1\nsource: {urls: [%q]}\nfetch: {use: local, browser: chrome}\nstages: [{use: css, fields: {title: h1}}]\n", pageURL)
	svc := core.New(core.Paths{Providers: t.TempDir(), Browsers: filepath.Join(t.TempDir(), "none")}, &stdout)

	result, _, err := svc.Run(t.Context(), []byte(spec), jobspec.ModePlain)
	if err != nil && strings.Contains(err.Error(), "neither was found") {
		t.Skip("no Chrome installed")
	}
	if err != nil || result.Succeeded != 1 {
		t.Fatalf("result %+v, err %v; want one page", result, err)
	}

	var item struct {
		Tier string
		Data map[string][]string
	}
	if err := json.Unmarshal(stdout.Bytes(), &item); err != nil {
		t.Fatalf("%v in %s", err, &stdout)
	}
	if item.Tier != "local" || !slices.Equal(item.Data["title"], []string{"Built by JavaScript"}) {
		t.Errorf("tier %q, data %v; want local and the title built by JavaScript", item.Tier, item.Data)
	}
}
