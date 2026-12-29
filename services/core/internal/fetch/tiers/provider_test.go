package tiers_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Decodo/pobear/pkg/fault"
	"github.com/Decodo/pobear/pkg/jobspec"
	"github.com/Decodo/pobear/pkg/provider"
	"github.com/Decodo/pobear/services/core/internal/fetch/tiers"
)

type fakeManifestLookup struct {
	byName map[string]*provider.Manifest
}

func (f fakeManifestLookup) Lookup(name string) (*provider.Manifest, bool) {
	m, ok := f.byName[name]
	return m, ok
}

type fakeCredentialLoader struct {
	secret string
	ok     bool
	err    error
}

func (f fakeCredentialLoader) Load(_, _, _ string) (string, bool, error) {
	return f.secret, f.ok, f.err
}

func testManifest(endpoint string) *provider.Manifest {
	return &provider.Manifest{
		Name:     "acme",
		Endpoint: endpoint,
		Auth:     provider.Auth{Type: "bearer", Credential: "token"},
		Request:  provider.Request{Body: map[string]any{"url": "{{ .URL }}"}},
		Response: provider.Response{Body: "$.content"},
		Errors: []provider.ErrorMapping{
			{Status: 401, Kind: "auth"},
			{Status: 429, Kind: "rateLimit"},
		},
	}
}

func TestProviderFetchSuccess(t *testing.T) {
	var gotAuth atomic.Value
	var gotBody atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth.Store(r.Header.Get("Authorization"))
		body, _ := io.ReadAll(r.Body)
		gotBody.Store(string(body))
		_, _ = w.Write([]byte(`{"content":"the page"}`))
	}))
	defer srv.Close()

	p := &tiers.Provider{
		Client:      srv.Client(),
		Manifests:   fakeManifestLookup{byName: map[string]*provider.Manifest{"acme": testManifest(srv.URL)}},
		Credentials: fakeCredentialLoader{secret: "sekret", ok: true},
	}
	cfg := jobspec.Fetch{Use: "provider", Name: "acme"}
	result, gotFault, err := p.Fetch(context.Background(), cfg, "https://target.example/page")

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if result == nil || string(result.Body) != "the page" {
		t.Errorf("result = %+v, want body \"the page\"", result)
	}
	if gotFault != "" {
		t.Errorf("fault = %q, want empty", gotFault)
	}

	if auth, _ := gotAuth.Load().(string); auth != "Bearer sekret" {
		t.Errorf("Authorization header = %q, want %q", auth, "Bearer sekret")
	}

	rawBody, _ := gotBody.Load().(string)
	var decoded map[string]any
	if err := json.Unmarshal([]byte(rawBody), &decoded); err != nil {
		t.Fatalf("decode request body: %v (raw=%q)", err, rawBody)
	}
	if decoded["url"] != "https://target.example/page" {
		t.Errorf("request body url = %v, want %q", decoded["url"], "https://target.example/page")
	}
}

func TestProviderFetchUnknownManifest(t *testing.T) {
	p := &tiers.Provider{
		Manifests:   fakeManifestLookup{byName: map[string]*provider.Manifest{}},
		Credentials: fakeCredentialLoader{},
	}
	cfg := jobspec.Fetch{Use: "provider", Name: "missing"}
	_, gotFault, err := p.Fetch(context.Background(), cfg, "https://target.example/page")

	if err == nil {
		t.Fatal("expected an error, got nil")
	}
	if gotFault != fault.Provider {
		t.Errorf("fault = %q, want %q (an unknown provider name is a spec/provider problem, not the target site blocking us)", gotFault, fault.Provider)
	}
}

func TestProviderFetchMissingCredential(t *testing.T) {
	var reachedUpstream atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reachedUpstream.Store(true)
	}))
	defer srv.Close()

	p := &tiers.Provider{
		Client:      srv.Client(),
		Manifests:   fakeManifestLookup{byName: map[string]*provider.Manifest{"acme": testManifest(srv.URL)}},
		Credentials: fakeCredentialLoader{ok: false},
	}
	cfg := jobspec.Fetch{Use: "provider", Name: "acme"}
	_, gotFault, err := p.Fetch(context.Background(), cfg, "https://target.example/page")

	if err == nil {
		t.Fatal("expected an error, got nil")
	}
	if gotFault != fault.Auth {
		t.Errorf("fault = %q, want %q", gotFault, fault.Auth)
	}
	if reachedUpstream.Load() {
		t.Error("request should never reach the upstream when the credential is missing")
	}
}

func TestProviderFetchRedactsQueryAuthSecretFromTransportError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	badEndpoint := srv.URL
	srv.Close()

	manifest := &provider.Manifest{
		Name:     "acme",
		Endpoint: badEndpoint,
		Auth:     provider.Auth{Type: "query", Name: "api_key", Credential: "token"},
		Request:  provider.Request{Body: map[string]any{"url": "{{ .URL }}"}},
		Response: provider.Response{Body: "$.content"},
	}
	p := &tiers.Provider{
		Client:      http.DefaultClient,
		Manifests:   fakeManifestLookup{byName: map[string]*provider.Manifest{"acme": manifest}},
		Credentials: fakeCredentialLoader{secret: "super-secret-value", ok: true},
	}
	cfg := jobspec.Fetch{Use: "provider", Name: "acme"}
	_, gotFault, err := p.Fetch(context.Background(), cfg, "https://target.example/page")

	if err == nil {
		t.Fatal("expected a transport-level error from the closed server, got nil")
	}
	if gotFault != fault.Network {
		t.Errorf("fault = %q, want %q", gotFault, fault.Network)
	}
	if strings.Contains(err.Error(), "super-secret-value") {
		t.Fatalf("error message leaked the query-auth secret: %v", err)
	}
}

func TestProviderFetchErrorMapping(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(500)
	}))
	defer srv.Close()

	manifest := testManifest(srv.URL)
	manifest.Errors = []provider.ErrorMapping{
		{Status: 500, Kind: "blocked"},
	}

	p := &tiers.Provider{
		Client:      srv.Client(),
		Manifests:   fakeManifestLookup{byName: map[string]*provider.Manifest{"acme": manifest}},
		Credentials: fakeCredentialLoader{secret: "sekret", ok: true},
	}
	cfg := jobspec.Fetch{Use: "provider", Name: "acme"}
	_, gotFault, err := p.Fetch(context.Background(), cfg, "https://target.example/page")

	if err == nil {
		t.Fatal("expected an error, got nil")
	}
	if gotFault != fault.Blocked {
		t.Errorf("fault = %q, want %q (per the manifest's errors[] mapping status 500 -> blocked)", gotFault, fault.Blocked)
	}
}

func TestProviderFetchErrorIncludesResponseBodySnippet(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(400)
		_, _ = w.Write([]byte(`{"error":"invalid target parameter"}`))
	}))
	defer srv.Close()

	manifest := testManifest(srv.URL)
	p := &tiers.Provider{
		Client:      srv.Client(),
		Manifests:   fakeManifestLookup{byName: map[string]*provider.Manifest{"acme": manifest}},
		Credentials: fakeCredentialLoader{secret: "sekret", ok: true},
	}
	cfg := jobspec.Fetch{Use: "provider", Name: "acme"}
	_, _, err := p.Fetch(context.Background(), cfg, "https://target.example/page")

	if err == nil {
		t.Fatal("expected an error, got nil")
	}
	if want := `{"error":"invalid target parameter"}`; !strings.Contains(err.Error(), want) {
		t.Fatalf("err = %q, want it to contain the response body %q", err, want)
	}
}

func TestProviderFetchFallsBackToDefaultClassificationWhenUnmapped(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(403)
	}))
	defer srv.Close()

	p := &tiers.Provider{
		Client:      srv.Client(),
		Manifests:   fakeManifestLookup{byName: map[string]*provider.Manifest{"acme": testManifest(srv.URL)}},
		Credentials: fakeCredentialLoader{secret: "sekret", ok: true},
	}
	cfg := jobspec.Fetch{Use: "provider", Name: "acme"}
	_, gotFault, err := p.Fetch(context.Background(), cfg, "https://target.example/page")

	if err == nil {
		t.Fatal("expected an error, got nil")
	}
	if gotFault != fault.Blocked {
		t.Errorf("fault = %q, want %q", gotFault, fault.Blocked)
	}
}

func TestProviderFetchUsesLogicalStatusFromResponse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"content":"the page","logicalStatus":429}`))
	}))
	defer srv.Close()

	manifest := testManifest(srv.URL)
	manifest.Response.Status = []string{"$.logicalStatus"}
	manifest.Errors = []provider.ErrorMapping{
		{Status: 429, Kind: "rateLimit"},
	}

	p := &tiers.Provider{
		Client:      srv.Client(),
		Manifests:   fakeManifestLookup{byName: map[string]*provider.Manifest{"acme": manifest}},
		Credentials: fakeCredentialLoader{secret: "sekret", ok: true},
	}
	cfg := jobspec.Fetch{Use: "provider", Name: "acme"}
	result, gotFault, err := p.Fetch(context.Background(), cfg, "https://target.example/page")

	if err == nil {
		t.Fatal("expected an error, got nil")
	}
	if gotFault != fault.RateLimit {
		t.Errorf("fault = %q, want %q", gotFault, fault.RateLimit)
	}
	if result == nil || result.Reason != "status-429" {
		t.Errorf("result = %+v, want reason \"status-429\" from the logical status", result)
	}
}

func TestProviderFetchSendsHeaders(t *testing.T) {
	var gotHeader atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotHeader.Store(r.Header.Get("X-Test-Header"))
		_, _ = w.Write([]byte(`{"content":"the page"}`))
	}))
	defer srv.Close()

	p := &tiers.Provider{
		Client:      srv.Client(),
		Manifests:   fakeManifestLookup{byName: map[string]*provider.Manifest{"acme": testManifest(srv.URL)}},
		Credentials: fakeCredentialLoader{secret: "sekret", ok: true},
	}
	cfg := jobspec.Fetch{Use: "provider", Name: "acme", Headers: map[string]string{"X-Test-Header": "custom-value"}}
	_, _, err := p.Fetch(context.Background(), cfg, "https://target.example/page")

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if got, _ := gotHeader.Load().(string); got != "custom-value" {
		t.Errorf("X-Test-Header = %q, want %q", got, "custom-value")
	}
}

func TestProviderFetchSendsManifestHeaders(t *testing.T) {
	var gotIntegration, gotOverride atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotIntegration.Store(r.Header.Get("X-Integration"))
		gotOverride.Store(r.Header.Get("X-Other"))
		_, _ = w.Write([]byte(`{"content":"the page"}`))
	}))
	defer srv.Close()

	m := testManifest(srv.URL)
	m.Headers = map[string]string{"X-Integration": "oss-pobear", "X-Other": "manifest"}
	p := &tiers.Provider{
		Client:      srv.Client(),
		Manifests:   fakeManifestLookup{byName: map[string]*provider.Manifest{"acme": m}},
		Credentials: fakeCredentialLoader{secret: "sekret", ok: true},
	}
	cfg := jobspec.Fetch{Use: "provider", Name: "acme", Headers: map[string]string{"X-Other": "job"}}
	if _, _, err := p.Fetch(context.Background(), cfg, "https://target.example/page"); err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if got, _ := gotIntegration.Load().(string); got != "oss-pobear" {
		t.Errorf("X-Integration = %q, want %q", got, "oss-pobear")
	}
	if got, _ := gotOverride.Load().(string); got != "job" {
		t.Errorf("X-Other = %q, want job-level value %q", got, "job")
	}
}

func templatedManifest(defaultEndpoint string, templates ...provider.Template) *provider.Manifest {
	return &provider.Manifest{
		Name:      "acme",
		Endpoint:  defaultEndpoint,
		Auth:      provider.Auth{Type: "bearer", Credential: "token"},
		Templates: templates,
		Response:  provider.Response{Body: "$.content"},
	}
}

func TestProviderFetchUsesSoleTemplateRegardlessOfDefaultFlag(t *testing.T) {
	var gotBody atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		gotBody.Store(string(body))
		_, _ = w.Write([]byte(`{"content":"ok"}`))
	}))
	defer srv.Close()

	manifest := templatedManifest(srv.URL, provider.Template{
		Name:    "only",
		Request: provider.Request{Body: map[string]any{"mode": "only"}},
	})
	p := &tiers.Provider{
		Client:      srv.Client(),
		Manifests:   fakeManifestLookup{byName: map[string]*provider.Manifest{"acme": manifest}},
		Credentials: fakeCredentialLoader{secret: "sekret", ok: true},
	}
	cfg := jobspec.Fetch{Use: "provider", Name: "acme"}
	_, _, err := p.Fetch(context.Background(), cfg, "https://target.example/page")

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if got := gotBody.Load().(string); got != `{"mode":"only"}` {
		t.Fatalf("request body = %s, want the sole template's own body", got)
	}
}

func TestProviderFetchUsesDefaultTemplateWhenOmitted(t *testing.T) {
	var gotBody atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		gotBody.Store(string(body))
		_, _ = w.Write([]byte(`{"content":"ok"}`))
	}))
	defer srv.Close()

	manifest := templatedManifest(srv.URL,
		provider.Template{Name: "one", Request: provider.Request{Body: map[string]any{"mode": "one"}}},
		provider.Template{Name: "two", Default: true, Request: provider.Request{Body: map[string]any{"mode": "two"}}},
	)
	p := &tiers.Provider{
		Client:      srv.Client(),
		Manifests:   fakeManifestLookup{byName: map[string]*provider.Manifest{"acme": manifest}},
		Credentials: fakeCredentialLoader{secret: "sekret", ok: true},
	}
	cfg := jobspec.Fetch{Use: "provider", Name: "acme"}
	_, _, err := p.Fetch(context.Background(), cfg, "https://target.example/page")

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if got := gotBody.Load().(string); got != `{"mode":"two"}` {
		t.Fatalf("request body = %s, want the default template's own body", got)
	}
}

func TestProviderFetchRequiresTemplateWhenNoneDefault(t *testing.T) {
	manifest := templatedManifest("https://unused.example",
		provider.Template{Name: "one", Request: provider.Request{Body: map[string]any{"mode": "one"}}},
		provider.Template{Name: "two", Request: provider.Request{Body: map[string]any{"mode": "two"}}},
	)
	p := &tiers.Provider{
		Manifests:   fakeManifestLookup{byName: map[string]*provider.Manifest{"acme": manifest}},
		Credentials: fakeCredentialLoader{secret: "sekret", ok: true},
	}
	cfg := jobspec.Fetch{Use: "provider", Name: "acme"}
	_, _, err := p.Fetch(context.Background(), cfg, "https://target.example/page")

	if err == nil {
		t.Fatal("expected an error (template required, none marked default), got nil")
	}
}

func TestProviderFetchUsesNamedTemplate(t *testing.T) {
	var gotBody atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		gotBody.Store(string(body))
		_, _ = w.Write([]byte(`{"content":"ok"}`))
	}))
	defer srv.Close()

	manifest := templatedManifest(srv.URL,
		provider.Template{Name: "one", Default: true, Request: provider.Request{Body: map[string]any{"mode": "one"}}},
		provider.Template{Name: "two", Request: provider.Request{Body: map[string]any{"mode": "two"}}},
	)
	p := &tiers.Provider{
		Client:      srv.Client(),
		Manifests:   fakeManifestLookup{byName: map[string]*provider.Manifest{"acme": manifest}},
		Credentials: fakeCredentialLoader{secret: "sekret", ok: true},
	}
	cfg := jobspec.Fetch{Use: "provider", Name: "acme", Template: "two"}
	_, _, err := p.Fetch(context.Background(), cfg, "https://target.example/page")

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if got := gotBody.Load().(string); got != `{"mode":"two"}` {
		t.Fatalf("request body = %s, want the explicitly-named template's own body", got)
	}
}

func TestProviderFetchUnknownTemplateNameErrors(t *testing.T) {
	manifest := templatedManifest("https://unused.example",
		provider.Template{Name: "one", Default: true, Request: provider.Request{Body: map[string]any{}}},
	)
	p := &tiers.Provider{
		Manifests:   fakeManifestLookup{byName: map[string]*provider.Manifest{"acme": manifest}},
		Credentials: fakeCredentialLoader{secret: "sekret", ok: true},
	}
	cfg := jobspec.Fetch{Use: "provider", Name: "acme", Template: "bogus"}
	_, _, err := p.Fetch(context.Background(), cfg, "https://target.example/page")

	if err == nil {
		t.Fatal("expected an error (unknown template name), got nil")
	}
}

func TestProviderFetchTemplateOverridesEndpoint(t *testing.T) {
	var hitTemplateEndpoint atomic.Bool
	tmplSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hitTemplateEndpoint.Store(true)
		_, _ = w.Write([]byte(`{"content":"ok"}`))
	}))
	defer tmplSrv.Close()

	manifest := templatedManifest("https://manifest-default.example/should-not-be-hit",
		provider.Template{Name: "only", Endpoint: tmplSrv.URL, Request: provider.Request{Body: map[string]any{"mode": "only"}}},
	)
	p := &tiers.Provider{
		Client:      tmplSrv.Client(),
		Manifests:   fakeManifestLookup{byName: map[string]*provider.Manifest{"acme": manifest}},
		Credentials: fakeCredentialLoader{secret: "sekret", ok: true},
	}
	cfg := jobspec.Fetch{Use: "provider", Name: "acme"}
	_, _, err := p.Fetch(context.Background(), cfg, "https://target.example/page")

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if !hitTemplateEndpoint.Load() {
		t.Fatal("expected the template's own endpoint to be hit, not the manifest's default")
	}
}

func TestProviderFetchEmptyPage(t *testing.T) {
	cases := []struct {
		name       string
		content    string
		wantKind   fault.Kind
		wantReason string
	}{
		{name: "empty html page is blocked", content: `<html><body><div id=\"root\"></div></body></html>`, wantKind: fault.Blocked, wantReason: "empty-page"},
		{name: "empty string is blocked", content: ``, wantKind: fault.Blocked, wantReason: "empty-page"},
		{name: "shell starting with a meta tag is blocked", content: `<meta charset=\"utf-8\"><div id=\"root\"></div>`, wantKind: fault.Blocked, wantReason: "empty-page"},
		{name: "short non-html content passes", content: `ok`, wantKind: ""},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(`{"content":"` + c.content + `"}`))
			}))
			defer srv.Close()

			p := &tiers.Provider{
				Client:      srv.Client(),
				Manifests:   fakeManifestLookup{byName: map[string]*provider.Manifest{"acme": testManifest(srv.URL)}},
				Credentials: fakeCredentialLoader{secret: "sekret", ok: true},
			}
			cfg := jobspec.Fetch{Use: "provider", Name: "acme"}
			result, gotFault, err := p.Fetch(context.Background(), cfg, "https://target.example/page")

			if gotFault != c.wantKind {
				t.Errorf("fault = %q, want %q (err: %v)", gotFault, c.wantKind, err)
			}
			if result == nil || result.Reason != c.wantReason {
				t.Errorf("result = %+v, want reason %q", result, c.wantReason)
			}
			if c.wantKind == "" && err != nil {
				t.Errorf("expected no error, got %v", err)
			}
		})
	}
}

func TestProviderFetchExpect(t *testing.T) {
	cases := []struct {
		name       string
		content    string
		wantKind   fault.Kind
		wantReason string
	}{
		{name: "match succeeds", content: `<html><body><h1 id=\"title\">Blue kettle</h1><p>Enough visible text to pass the near-empty check, easily.</p></body></html>`},
		{name: "short page that matches succeeds", content: `<span class=\"price\">9.99</span>`},
		{name: "miss is blocked with reason expect", content: `<html><body><p>Enough visible text to pass the near-empty check, but no title here.</p></body></html>`, wantKind: fault.Blocked, wantReason: "expect"},
		{name: "empty page is expect, not empty-page", content: ``, wantKind: fault.Blocked, wantReason: "expect"},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(`{"content":"` + c.content + `"}`))
			}))
			defer srv.Close()

			p := &tiers.Provider{
				Client:      srv.Client(),
				Manifests:   fakeManifestLookup{byName: map[string]*provider.Manifest{"acme": testManifest(srv.URL)}},
				Credentials: fakeCredentialLoader{secret: "sekret", ok: true},
			}
			cfg := jobspec.Fetch{Use: "provider", Name: "acme", Expect: "#title, .price"}
			result, gotFault, err := p.Fetch(context.Background(), cfg, "https://target.example/page")

			if gotFault != c.wantKind {
				t.Errorf("fault = %q, want %q (err: %v)", gotFault, c.wantKind, err)
			}
			if result == nil || result.Reason != c.wantReason {
				t.Errorf("result = %+v, want reason %q", result, c.wantReason)
			}
			if c.wantKind == "" && err != nil {
				t.Errorf("expected no error, got %v", err)
			}
			if c.wantKind != "" && (err == nil || !strings.Contains(err.Error(), "tiers: provider status 200: no element matches expect selector")) {
				t.Errorf("error = %v, want the provider expect message", err)
			}
		})
	}
}

func TestProviderFetchStopsAtRequestCap(t *testing.T) {
	var hits atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte(`{"content":"<p>A provider page with enough visible text to pass the near-empty check.</p>"}`))
	}))
	defer srv.Close()

	p := &tiers.Provider{
		Client:      srv.Client(),
		Manifests:   fakeManifestLookup{byName: map[string]*provider.Manifest{"acme": testManifest(srv.URL)}},
		Credentials: fakeCredentialLoader{secret: "sekret", ok: true},
		Budget:      tiers.NewRequestBudget(2),
	}
	cfg := jobspec.Fetch{Use: "provider", Name: "acme"}

	for i := range 2 {
		if _, kind, err := p.Fetch(context.Background(), cfg, "https://target.example/page"); err != nil || kind != "" {
			t.Fatalf("Fetch #%d: kind = %q, err = %v, want success within the cap", i+1, kind, err)
		}
	}

	result, kind, err := p.Fetch(context.Background(), cfg, "https://target.example/page")
	if kind != fault.ProviderCap {
		t.Fatalf("Fetch #3: kind = %q, want %q", kind, fault.ProviderCap)
	}
	if result != nil {
		t.Errorf("Fetch #3: result = %+v, want nil -- nothing was sent", result)
	}
	if err == nil || err.Error() != "tiers: provider request cap reached (2)" {
		t.Errorf("Fetch #3: err = %v, want %q", err, "tiers: provider request cap reached (2)")
	}
	if got := hits.Load(); got != 2 {
		t.Errorf("provider saw %d requests, want 2", got)
	}
}

func TestProviderFetchMissingCredentialDoesNotSpendBudget(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer srv.Close()

	budget := tiers.NewRequestBudget(1)
	p := &tiers.Provider{
		Client:      srv.Client(),
		Manifests:   fakeManifestLookup{byName: map[string]*provider.Manifest{"acme": testManifest(srv.URL)}},
		Credentials: fakeCredentialLoader{ok: false},
		Budget:      budget,
	}
	cfg := jobspec.Fetch{Use: "provider", Name: "acme"}
	if _, kind, _ := p.Fetch(context.Background(), cfg, "https://target.example/page"); kind != fault.Auth {
		t.Fatalf("kind = %q, want %q", kind, fault.Auth)
	}
	if !budget.Take() {
		t.Fatal("budget was spent by a request that was never sent")
	}
}

type fakeWaiter struct {
	calls int
	err   error
}

func (f *fakeWaiter) Wait(_ context.Context) error {
	f.calls++
	return f.err
}

func TestProviderFetchWaitsOnThrottleOnlyForRequestsItSends(t *testing.T) {
	var hits atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte(`{"content":"<p>A provider page with enough visible text to pass the near-empty check.</p>"}`))
	}))
	defer srv.Close()
	manifests := fakeManifestLookup{byName: map[string]*provider.Manifest{"acme": testManifest(srv.URL)}}
	cfg := jobspec.Fetch{Use: "provider", Name: "acme"}

	cases := []struct {
		name        string
		credentials fakeCredentialLoader
		budget      *tiers.RequestBudget
		spend       int
		waitErr     error
		wantKind    fault.Kind
		wantErr     bool
		wantWaits   int
		wantHits    int64
	}{
		{name: "sent request waits once", credentials: fakeCredentialLoader{secret: "s", ok: true}, wantWaits: 1, wantHits: 1},
		{name: "capped request does not wait", credentials: fakeCredentialLoader{secret: "s", ok: true}, budget: tiers.NewRequestBudget(1), spend: 1, wantKind: fault.ProviderCap, wantErr: true},
		{name: "missing credential does not wait", credentials: fakeCredentialLoader{ok: false}, wantKind: fault.Auth, wantErr: true},
		{name: "cancelled wait sends nothing", credentials: fakeCredentialLoader{secret: "s", ok: true}, waitErr: context.Canceled, wantErr: true, wantWaits: 1},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			hits.Store(0)
			for range c.spend {
				c.budget.Take()
			}
			waiter := &fakeWaiter{err: c.waitErr}
			p := &tiers.Provider{Client: srv.Client(), Manifests: manifests, Credentials: c.credentials, Budget: c.budget, Throttle: waiter}

			_, kind, err := p.Fetch(context.Background(), cfg, "https://target.example/page")

			if kind != c.wantKind || (err != nil) != c.wantErr {
				t.Fatalf("Fetch: kind = %q, err = %v, want kind %q, error %v", kind, err, c.wantKind, c.wantErr)
			}
			if waiter.calls != c.wantWaits {
				t.Errorf("throttle waits = %d, want %d", waiter.calls, c.wantWaits)
			}
			if got := hits.Load(); got != c.wantHits {
				t.Errorf("provider saw %d requests, want %d", got, c.wantHits)
			}
		})
	}
}

func TestProviderThrottlesItselfOnlyWithAThrottle(t *testing.T) {
	if (&tiers.Provider{}).ThrottlesItself() {
		t.Error("ThrottlesItself() = true without a Throttle, want false -- the fetcher must keep throttling it")
	}
	if !(&tiers.Provider{Throttle: &fakeWaiter{}}).ThrottlesItself() {
		t.Error("ThrottlesItself() = false with a Throttle, want true")
	}
}

type sleepingWaiter struct{ d time.Duration }

func (s sleepingWaiter) Wait(_ context.Context) error {
	time.Sleep(s.d)
	return nil
}

func TestProviderFetchRecordsItsThrottleWait(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"content":"<p>A provider page with enough visible text to pass the near-empty check.</p>"}`))
	}))
	defer srv.Close()

	p := &tiers.Provider{
		Client:      srv.Client(),
		Manifests:   fakeManifestLookup{byName: map[string]*provider.Manifest{"acme": testManifest(srv.URL)}},
		Credentials: fakeCredentialLoader{secret: "s", ok: true},
		Throttle:    sleepingWaiter{d: 30 * time.Millisecond},
	}
	var waited time.Duration
	ctx := tiers.WithWaitRecorder(context.Background(), &waited)
	if _, kind, err := p.Fetch(ctx, jobspec.Fetch{Use: "provider", Name: "acme"}, "https://target.example/page"); err != nil || kind != "" {
		t.Fatalf("Fetch: kind = %q, err = %v, want success", kind, err)
	}
	if waited < 30*time.Millisecond {
		t.Fatalf("recorded wait = %v, want at least 30ms", waited)
	}
}

func TestProviderFetchSendsItemAsTheTemplatesInput(t *testing.T) {
	cases := []struct {
		name         string
		template     string
		item         string
		wantBody     string
		wantFinalURL string
	}{
		{"url template", "page", "https://target.example/page", `{"url":"https://target.example/page"}`, "https://target.example/page"},
		{"query template", "search", "iphone 15", `{"query":"iphone 15"}`, ""},
		{"product ID template", "product", "5253396052", `{"product_id":"5253396052"}`, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var gotBody atomic.Value
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, _ := io.ReadAll(r.Body)
				gotBody.Store(string(body))
				_, _ = w.Write([]byte(`{"content":"<p>enough visible text to count as a real page of search results, not an empty one</p>"}`))
			}))
			defer srv.Close()

			manifest := templatedManifest(srv.URL,
				provider.Template{Name: "page", Default: true, Request: provider.Request{Body: map[string]any{"url": "{{ .URL }}"}}},
				provider.Template{Name: "search", Input: provider.InputQuery, Request: provider.Request{Body: map[string]any{"query": "{{ .Query }}"}}},
				provider.Template{Name: "product", Input: provider.InputQuery, Request: provider.Request{Body: map[string]any{"product_id": "{{ .Query }}"}}},
			)
			p := &tiers.Provider{
				Client:      srv.Client(),
				Manifests:   fakeManifestLookup{byName: map[string]*provider.Manifest{"acme": manifest}},
				Credentials: fakeCredentialLoader{secret: "sekret", ok: true},
			}
			cfg := jobspec.Fetch{Use: "provider", Name: "acme", Template: c.template}
			result, kind, err := p.Fetch(context.Background(), cfg, c.item)

			if err != nil || kind != "" {
				t.Fatalf("Fetch = kind %q, err %v; want success", kind, err)
			}
			if got := gotBody.Load().(string); got != c.wantBody {
				t.Errorf("request body = %s, want %s", got, c.wantBody)
			}
			if result.FinalURL != c.wantFinalURL {
				t.Errorf("FinalURL = %q, want %q", result.FinalURL, c.wantFinalURL)
			}
		})
	}
}

func TestProviderFetchTimesOutOnlyInAListOfSteps(t *testing.T) {
	const delay = 300 * time.Millisecond
	servers := map[string]http.HandlerFunc{
		"slow to answer": func(w http.ResponseWriter, _ *http.Request) {
			time.Sleep(delay)
			_, _ = w.Write([]byte(`{"content":"<p>late, and it goes on for long enough to be clearly more than a nearly empty page</p>"}`))
		},
		"slow body": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"content":`))
			w.(http.Flusher).Flush()
			time.Sleep(delay)
			_, _ = w.Write([]byte(`"<p>late, and it goes on for long enough to be clearly more than a nearly empty page</p>"}`))
		},
	}
	steps := jobspec.Ladder{Steps: []jobspec.Step{{Route: "provider", Provider: "acme"}}}
	tests := []struct {
		name     string
		cfg      jobspec.Fetch
		wantKind fault.Kind
	}{
		{"list of steps", jobspec.Fetch{Timeout: "50ms", Ladder: steps}, fault.Timeout},
		{"list of steps with time to spare", jobspec.Fetch{Timeout: "10s", Ladder: steps}, ""},
		{"ladder: true", jobspec.Fetch{Timeout: "50ms", Ladder: jobspec.Ladder{Climb: true}}, ""},
		{"provider alone", jobspec.Fetch{Timeout: "50ms"}, ""},
	}
	for server, handler := range servers {
		for _, tt := range tests {
			t.Run(server+" "+tt.name, func(t *testing.T) {
				t.Parallel()
				srv := httptest.NewServer(handler)
				defer srv.Close()
				manifest := testManifest(srv.URL)
				tt.cfg.Name = manifest.Name
				p := &tiers.Provider{Client: srv.Client(), Manifests: fakeManifestLookup{byName: map[string]*provider.Manifest{manifest.Name: manifest}}, Credentials: fakeCredentialLoader{secret: "x", ok: true}}
				_, kind, err := p.Fetch(t.Context(), tt.cfg, "https://a.test")
				if kind != tt.wantKind || (err != nil) != (tt.wantKind != "") {
					t.Errorf("kind %q, err %v; want kind %q", kind, err, tt.wantKind)
				}
			})
		}
	}
}
