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
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/Decodo/pobear/pkg/fault"
	"github.com/Decodo/pobear/pkg/jobspec"
	"github.com/Decodo/pobear/services/core"
)

type stepsSite struct {
	url   string
	paths core.Paths

	mu   sync.Mutex
	hits []string
}

func newStepsSite(t *testing.T) *stepsSite {
	t.Helper()
	s := &stepsSite{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		s.mu.Lock()
		s.hits = append(s.hits, strings.TrimSpace(r.URL.Path+" "+string(body)))
		s.mu.Unlock()
		switch r.URL.Path {
		case "/blocked", "/acme":
			w.WriteHeader(http.StatusForbidden)
		case "/beta":
			fmt.Fprint(w, `{"content":"served by beta"}`)
		default:
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, `<div id="app"></div><script>app.innerHTML = "<h1>Built</h1><p>`+strings.Repeat("Some visible text. ", 5)+`</p>"</script>`)
		}
	}))
	t.Cleanup(srv.Close)
	s.url = srv.URL

	s.paths = core.Paths{Providers: t.TempDir(), Browsers: t.TempDir(), Credentials: filepath.Join(t.TempDir(), "none")}
	for _, name := range []string{"acme", "beta", "locked"} {
		s.write(t, s.paths.Providers, name, fmt.Sprintf(`
name: %[1]s
endpoint: %[2]s/%[1]s
auth: {type: bearer, credential: token}
templates:
  - name: page
    default: true
    options: [{name: render, type: bool}, {name: geo, type: string}]
    request: {body: {template: page, url: "{{ .URL }}", render: "{{ .Options.render }}", geo: "{{ .Options.geo }}"}}
  - name: product
    request: {body: {template: product, url: "{{ .URL }}"}}
  - name: search
    input: query
    request: {body: {q: "{{ .Query }}"}}
response: {body: "$.content"}
`, name, s.url))
	}
	t.Setenv("POBEAR_PROVIDER_ACME_TOKEN", "x")
	t.Setenv("POBEAR_PROVIDER_BETA_TOKEN", "x")
	return s
}

func (*stepsSite) write(t *testing.T, dir, name, manifest string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name+".yaml"), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
}

func (s *stepsSite) run(t *testing.T, path, fetch string) (item map[string]any, failures []string, kind fault.Kind, err error) {
	t.Helper()
	var stdout bytes.Buffer
	spec := fmt.Sprintf("version: 1\nsource: {urls: [%q]}\nlimits: {retries: 1}\nfetch: %s\n", s.url+path, fetch)
	result, kind, err := core.New(s.paths, &stdout).Run(t.Context(), []byte(spec), jobspec.ModePlain)
	if stdout.Len() > 0 {
		if err := json.Unmarshal(stdout.Bytes(), &item); err != nil {
			t.Fatalf("%v in %s", err, &stdout)
		}
	}
	return item, result.Errors, kind, err
}

func TestStepsGiveEachProviderItsOwnSettings(t *testing.T) {
	s := newStepsSite(t)
	item, _, _, err := s.run(t, "/blocked", `{ladder: [provider+acme, local, provider+beta+render], providers: {acme: {options: {geo: de}}, beta: {options: {geo: us}}}}`)
	if err != nil || item["body"] != "served by beta" {
		t.Fatalf("item %v, err %v; want the page from beta", item, err)
	}
	target := s.url + "/blocked"
	want := []string{
		fmt.Sprintf(`/acme {"geo":"de","template":"page","url":%q}`, target),
		"/blocked",
		fmt.Sprintf(`/beta {"geo":"us","render":true,"template":"page","url":%q}`, target),
	}
	if !slices.Equal(s.hits, want) {
		t.Errorf("requests:\n%s\nwant:\n%s", strings.Join(s.hits, "\n"), strings.Join(want, "\n"))
	}

	if item["tier"] != "provider" || item["step"] != "provider+beta+render" {
		t.Errorf("tier %v, step %v; want provider, provider+beta+render", item["tier"], item["step"])
	}
	var steps []any
	for _, a := range item["attempts"].([]any) {
		steps = append(steps, a.(map[string]any)["step"])
	}
	if !slices.Equal(steps, []any{"provider+acme", "local", "provider+beta+render"}) {
		t.Errorf("attempts have steps %v", steps)
	}
}

func TestFailedPagesNameTheStepsTried(t *testing.T) {
	s := newStepsSite(t)
	_, failures, _, err := s.run(t, "/blocked", `{ladder: [provider+acme, local]}`)
	want := s.url + "/blocked [blocked: status-403] after provider+acme, local: "
	if err != nil || len(failures) != 1 || !strings.HasPrefix(failures[0], want) {
		t.Errorf("failures %q, err %v; want one that starts with %q", failures, err, want)
	}

	_, failures, _, err = s.run(t, "/blocked", `{use: local, ladder: true, name: acme}`)
	want = s.url + "/blocked [blocked: status-403]: "
	if err != nil || len(failures) != 1 || !strings.HasPrefix(failures[0], want) {
		t.Errorf("without a list: failures %q, err %v; want one that starts with %q", failures, err, want)
	}
}

func TestStepsAreCheckedBeforeAnyRequest(t *testing.T) {
	s := newStepsSite(t)
	s.write(t, s.paths.Browsers, "gone", "name: gone\ncommand: [./missing]\n")
	s.write(t, s.paths.Browsers, "moved", "name: moved\nexecutable: /nope/chrome\n")
	s.write(t, s.paths.Browsers, "present", "name: present\nexecutable: go\n")
	s.write(t, s.paths.Providers, "typed", fmt.Sprintf(`
name: typed
endpoint: %s
auth: {type: bearer, credential: token}
options: [{name: geo, type: string, pattern: "^[a-z]{2}$"}, {name: size, type: int, min: 1, max: 5}, {name: device, type: enum, values: [desktop, mobile]}, {name: parse, type: bool}]
request: {body: {url: "{{ .URL }}"}}
response: {body: "$.content"}
`, s.url))
	t.Setenv("POBEAR_PROVIDER_TYPED_TOKEN", "x")
	for name, templates := range map[string]string{
		"choosy": `[{name: a, request: {body: {url: "{{ .URL }}"}}}, {name: b, request: {body: {url: "{{ .URL }}"}}}]`,
		"finder": `[{name: search, input: query, request: {body: {q: "{{ .Query }}"}}}]`,
		"plain":  `[{name: page, request: {body: {url: "{{ .URL }}"}}}]`,
	} {
		s.write(t, s.paths.Providers, name, fmt.Sprintf("name: %s\nendpoint: %s\nauth: {type: bearer, credential: token}\ntemplates: %s\nresponse: {body: \"$.content\"}\n", name, s.url, templates))
	}
	tests := []struct {
		name     string
		fetch    string
		wantKind fault.Kind
		wantErr  string
	}{
		{"unknown provider", "{ladder: [local, provider+nope]}", fault.Spec, "`fetch.ladder[1]`: step \"provider+nope\": unknown provider \"nope\""},
		{"no default template", "{ladder: [local, provider+choosy]}", fault.Spec, "choosy has more than one template and none is marked default"},
		{"default template takes a query", "{ladder: [local, provider+finder]}", fault.Spec, "takes `query`, but `source.urls` needs"},
		{"no render option", "{ladder: [local, provider+plain+render]}", fault.Spec, "plain template `page` has no `render` option"},
		{"no credential", "{ladder: [local, provider+locked]}", fault.Auth, "missing credential for provider \"locked\""},
		{"unknown browser", "{ladder: [local, local+crome]}", fault.Spec, "`fetch.ladder[1]`: the browser in step \"local+crome\" must be one of `chrome`, `gone`, `moved`, `present`"},
		{"missing adapter", "{ladder: [local, local+gone]}", "", "missing\" not found; check `command:`"},
		{"missing executable", "{ladder: [local, local+moved]}", "", "browser \"moved\" didn't start: "},
		{"option of another provider", "{ladder: [local, provider+typed], name: typed, options: {zip: 1}}", fault.Spec, "`fetch.options.zip`: typed has no such option"},
		{"option of another template", "{ladder: [local, provider+acme], providers: {acme: {options: {zip: 1}}}}", fault.Spec, "`fetch.providers.acme.options.zip`: acme template `page` has no such option"},
		{"option pattern", "{ladder: [local, provider+typed], providers: {typed: {options: {geo: USA}}}}", fault.Spec, "`fetch.providers.typed.options.geo` must match pattern \"^[a-z]{2}$\", got \"USA\""},
		{"string option", "{ladder: [local, provider+typed], providers: {typed: {options: {geo: 12}}}}", fault.Spec, "must be a string, got 12; quote the value"},
		{"int option", "{ladder: [local, provider+typed], providers: {typed: {options: {size: big}}}}", fault.Spec, "must be an int, got \"big\""},
		{"int option too small", "{ladder: [local, provider+typed], providers: {typed: {options: {size: 0}}}}", fault.Spec, "must be >= 1, got 0"},
		{"int option too big", "{ladder: [local, provider+typed], providers: {typed: {options: {size: 6}}}}", fault.Spec, "must be <= 5, got 6"},
		{"enum option", "{ladder: [local, provider+typed], providers: {typed: {options: {device: tv}}}}", fault.Spec, "must be one of `desktop`, `mobile`, got tv"},
		{"bool option", "{ladder: [local, provider+typed], providers: {typed: {options: {parse: sure}}}}", fault.Spec, "must be a bool, got \"sure\""},
		{"SOCKS login", "{ladder: [local, proxy+present], proxy: \"socks5://u:p@127.0.0.1:1\"}", "", "Chrome can't log in to a SOCKS proxy"},
		{"proxy scheme", "{ladder: [local+present, proxy+present], proxy: \"ftp://127.0.0.1:1\"}", "", "proxy scheme \"ftp\" not supported"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, _, kind, err := s.run(t, "/", tt.fetch)
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) || kind != tt.wantKind {
				t.Errorf("kind %q, err %v; want %q and an error with %q", kind, err, tt.wantKind, tt.wantErr)
			}
		})
	}
	if len(s.hits) != 0 {
		t.Errorf("requests were sent: %q", s.hits)
	}
}

func TestBrowserStepsStartOnlyWhenReached(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the adapter is a shell command")
	}
	s := newStepsSite(t)
	started := filepath.Join(t.TempDir(), "started")
	s.write(t, s.paths.Browsers, "broken", fmt.Sprintf("name: broken\ncommand: [/bin/sh, -c, 'touch %s; exit 1']\n", started))

	item, _, _, err := s.run(t, "/", `{ladder: [provider+beta, local+broken]}`)
	if err != nil || item["body"] != "served by beta" {
		t.Fatalf("item %v, err %v; want the page from beta", item, err)
	}
	if _, err := os.Stat(started); err == nil {
		t.Error("the browser was started, though no page reached its step")
	}

	s.hits = nil
	_, failures, _, err := s.run(t, "/blocked", `{ladder: [local, local+broken, provider+beta]}`)
	if err != nil || len(failures) != 1 || !strings.Contains(failures[0], `browser "broken" didn't start`) {
		t.Errorf("failures %q, err %v; want one page that names the browser", failures, err)
	}
	if !slices.Equal(s.hits, []string{"/blocked"}) {
		t.Errorf("requests %q; a browser that doesn't start must not move the page on to a provider", s.hits)
	}
}

func TestLadderReachesAChromeStep(t *testing.T) {
	if testing.Short() {
		t.Skip("starts Chrome")
	}
	s := newStepsSite(t)
	item, _, _, err := s.run(t, "/", `{ladder: [local, local+chrome, provider+beta]}`)
	if err != nil && strings.Contains(err.Error(), "neither was found") {
		t.Skip("no Chrome installed")
	}
	if body, _ := item["body"].(string); err != nil || !strings.Contains(body, "<h1>Built</h1>") {
		t.Fatalf("item %v, err %v; want the page Chrome rendered", item, err)
	}
}
