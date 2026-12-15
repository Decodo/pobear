package providerator_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Decodo/pobear/pkg/provider"
	"github.com/Decodo/pobear/services/cli/internal/providerator"
)

func TestLoadEmptyDirStillReturnsEmbeddedManifests(t *testing.T) {
	p := providerator.New(t.TempDir())

	got, err := p.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if _, ok := providerator.Lookup(got, "decodo"); !ok {
		t.Fatalf("Load() = %v, want the embedded decodo manifest even with an empty providers directory", got)
	}
}

func TestLoadMissingDirStillReturnsEmbeddedManifests(t *testing.T) {
	p := providerator.New(filepath.Join(t.TempDir(), "does-not-exist"))

	got, err := p.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if _, ok := providerator.Lookup(got, "decodo"); !ok {
		t.Fatalf("Load() = %v, want the embedded decodo manifest even with a missing providers directory", got)
	}
}

func TestLoadDiskManifestOverridesEmbeddedOfSameName(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "decodo.yaml"), `
name: decodo
endpoint: https://custom.example.com/scrape
auth: {type: bearer, credential: token}
request: {body: {url: "{{ .URL }}"}}
response: {body: "$.html"}
`)
	p := providerator.New(dir)

	got, err := p.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	m, ok := providerator.Lookup(got, "decodo")
	if !ok {
		t.Fatal("Load() has no decodo manifest")
	}
	if m.Endpoint != "https://custom.example.com/scrape" {
		t.Fatalf("decodo.Endpoint = %q, want the on-disk override, not the embedded default", m.Endpoint)
	}
}

func TestLoadOneManifest(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "decodo.yaml"), `
name: decodo
endpoint: https://data.decodo.com/v1/scrape
auth: {type: bearer, credential: token}
request: {body: {url: "{{ .URL }}"}}
response: {body: "$.html"}
`)
	p := providerator.New(dir)

	got, err := p.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(got) != 1 || got[0].Name != "decodo" {
		t.Fatalf("Load() = %v, want one manifest named decodo", got)
	}
}

func TestLookupFound(t *testing.T) {
	manifests := []*provider.Manifest{{Name: "acme"}, {Name: "decodo"}}

	got, ok := providerator.Lookup(manifests, "decodo")
	if !ok || got.Name != "decodo" {
		t.Fatalf("Lookup() = %v, %v, want decodo manifest, true", got, ok)
	}
}

func TestLookupNotFound(t *testing.T) {
	manifests := []*provider.Manifest{{Name: "acme"}}

	_, ok := providerator.Lookup(manifests, "bogus")
	if ok {
		t.Fatalf("Lookup() ok = true, want false")
	}
}

func TestResolveTemplateNoTemplatesUsesTopLevelOptions(t *testing.T) {
	m := &provider.Manifest{
		Name:    "acme",
		Options: []provider.Option{{Name: "device", Type: "string"}},
	}

	got, err := providerator.ResolveTemplate(m, "")
	if err != nil {
		t.Fatalf("ResolveTemplate: %v", err)
	}
	if len(got) != 1 || got[0].Name != "device" {
		t.Fatalf("ResolveTemplate() = %v, want [device]", got)
	}
}

func TestResolveTemplateDefaultTemplateUsedWhenOmitted(t *testing.T) {
	m := &provider.Manifest{
		Name: "decodo",
		Templates: []provider.Template{
			{Name: "universal", Default: true, Options: []provider.Option{{Name: "render", Type: "bool"}}},
			{Name: "amazon_product", Options: []provider.Option{{Name: "domain", Type: "enum"}}},
		},
	}

	got, err := providerator.ResolveTemplate(m, "")
	if err != nil {
		t.Fatalf("ResolveTemplate: %v", err)
	}
	if len(got) != 1 || got[0].Name != "render" {
		t.Fatalf("ResolveTemplate() = %v, want [render] (universal, the default)", got)
	}
}

func TestResolveTemplateRequiredWhenNoneDefault(t *testing.T) {
	m := &provider.Manifest{
		Name: "acme",
		Templates: []provider.Template{
			{Name: "product", Options: []provider.Option{{Name: "domain", Type: "enum"}}},
			{Name: "search", Options: []provider.Option{{Name: "query", Type: "string"}}},
		},
	}

	_, err := providerator.ResolveTemplate(m, "")
	want := "acme has more than one template and none is marked default; --template is required"
	if err == nil || err.Error() != want {
		t.Fatalf("err = %v, want %q", err, want)
	}
}

func TestResolveTemplateNamedSelection(t *testing.T) {
	m := &provider.Manifest{
		Name: "acme",
		Templates: []provider.Template{
			{Name: "universal", Default: true, Options: []provider.Option{{Name: "render", Type: "bool"}}},
			{Name: "amazon_product", Options: []provider.Option{{Name: "domain", Type: "enum"}}},
		},
	}

	got, err := providerator.ResolveTemplate(m, "amazon_product")
	if err != nil {
		t.Fatalf("ResolveTemplate: %v", err)
	}
	if len(got) != 1 || got[0].Name != "domain" {
		t.Fatalf("ResolveTemplate() = %v, want [domain]", got)
	}
}

func TestResolveTemplateUnknownNameErrors(t *testing.T) {
	m := &provider.Manifest{
		Name:      "acme",
		Templates: []provider.Template{{Name: "universal", Default: true}},
	}

	_, err := providerator.ResolveTemplate(m, "bogus")
	if want := `acme has no template "bogus"`; err == nil || err.Error() != want {
		t.Fatalf("err = %v, want %q", err, want)
	}
}

func TestValidateOptionsBoolCoercion(t *testing.T) {
	declared := []provider.Option{{Name: "render", Type: "bool", Default: false}}

	got, err := providerator.ValidateOptions("acme", declared, map[string]string{"render": "true"})
	if err != nil {
		t.Fatalf("ValidateOptions: %v", err)
	}
	if got["render"] != true {
		t.Fatalf("got[render] = %v (%T), want true (bool)", got["render"], got["render"])
	}
}

func TestValidateOptionsIntCoercionAndRange(t *testing.T) {
	minV, maxV := 0, 60000
	declared := []provider.Option{{Name: "maxWait", Type: "int", Min: &minV, Max: &maxV}}

	got, err := providerator.ValidateOptions("acme", declared, map[string]string{"maxWait": "5000"})
	if err != nil {
		t.Fatalf("ValidateOptions: %v", err)
	}
	if got["maxWait"] != 5000 {
		t.Fatalf("got[maxWait] = %v, want 5000", got["maxWait"])
	}
}

func TestValidateOptionsErrors(t *testing.T) {
	minV, maxV := 0, 60000
	declared := []provider.Option{
		{Name: "render", Type: "bool"},
		{Name: "maxWait", Type: "int", Min: &minV, Max: &maxV},
		{Name: "geo", Type: "string", Pattern: "^[a-z]{2}$"},
		{Name: "device", Type: "enum", Values: []string{"desktop", "mobile"}},
	}
	tests := []struct {
		name string
		opts map[string]string
		want string
	}{
		{"unknown option", map[string]string{"sessionId": "abc"}, `acme has no option "sessionId"`},
		{"bool", map[string]string{"render": "yes"}, `acme option "render" must be a bool, got "yes"`},
		{"int", map[string]string{"maxWait": "soon"}, `acme option "maxWait" must be an int, got "soon"`},
		{"int below min", map[string]string{"maxWait": "-1"}, `acme option "maxWait" must be >= 0, got -1`},
		{"int above max", map[string]string{"maxWait": "70000"}, `acme option "maxWait" must be <= 60000, got 70000`},
		{"pattern", map[string]string{"geo": "USA"}, `acme option "geo" must match pattern "^[a-z]{2}$", got "USA"`},
		{"enum", map[string]string{"device": "tablet"}, `acme option "device" must be one of desktop, mobile, got "tablet"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := providerator.ValidateOptions("acme", declared, tt.opts)
			if err == nil || err.Error() != tt.want {
				t.Errorf("err = %v, want %q", err, tt.want)
			}
		})
	}
}

func TestValidateOptionsReportsTheFirstBadOptionByName(t *testing.T) {
	declared := []provider.Option{{Name: "render", Type: "bool"}}
	opts := map[string]string{"render": "yes", "a": "1", "b": "1", "c": "1", "d": "1"}
	for range 20 {
		_, err := providerator.ValidateOptions("acme", declared, opts)
		if want := `acme has no option "a"`; err == nil || err.Error() != want {
			t.Fatalf("err = %v, want %q", err, want)
		}
	}
}

func TestBuildSchemaWithTemplates(t *testing.T) {
	m := &provider.Manifest{
		Name: "decodo",
		Templates: []provider.Template{
			{Name: "universal", Default: true, Options: []provider.Option{
				{Name: "render", Type: "bool", Default: false},
				{Name: "geo", Type: "string", Pattern: "^[a-z]{2}$", WarnIfUnset: true},
			}},
			{Name: "amazon_product", Input: provider.InputQuery, Options: []provider.Option{
				{Name: "domain", Type: "enum", Values: []string{"com", "co.uk", "de"}, Default: "com"},
			}},
		},
	}

	got := providerator.BuildSchema(m)

	if got.Name != "decodo" {
		t.Fatalf("Name = %q, want decodo", got.Name)
	}
	if len(got.Templates) != 2 {
		t.Fatalf("len(Templates) = %d, want 2", len(got.Templates))
	}
	if !got.Templates[0].Default {
		t.Fatalf("Templates[0].Default = false, want true (universal)")
	}
	if len(got.Templates[0].Options) != 2 || got.Templates[0].Options[1].Pattern != "^[a-z]{2}$" {
		t.Fatalf("Templates[0].Options = %+v, want [render, geo] with geo's pattern set", got.Templates[0].Options)
	}
	if got.Templates[0].Options[0].WarnIfUnset || !got.Templates[0].Options[1].WarnIfUnset {
		t.Fatalf("Templates[0].Options = %+v, want WarnIfUnset only on geo", got.Templates[0].Options)
	}
	if got.Templates[0].Input != "url" || got.Templates[1].Input != "query" {
		t.Fatalf("template inputs = %q, %q, want url (the default when unset), query", got.Templates[0].Input, got.Templates[1].Input)
	}
	if got.Input != "" {
		t.Fatalf("Input = %q, want empty (each template carries its own)", got.Input)
	}
}

func TestBuildSchemaNoTemplates(t *testing.T) {
	m := &provider.Manifest{
		Name:    "acme",
		Options: []provider.Option{{Name: "device", Type: "string"}},
	}

	got := providerator.BuildSchema(m)

	if got.Name != "acme" {
		t.Fatalf("Name = %q, want acme", got.Name)
	}
	if got.Templates != nil {
		t.Fatalf("Templates = %v, want nil (no templates declared)", got.Templates)
	}
	if len(got.Options) != 1 || got.Options[0].Name != "device" {
		t.Fatalf("Options = %+v, want [device]", got.Options)
	}
	if got.Input != "url" {
		t.Fatalf("Input = %q, want url (the default when unset)", got.Input)
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}
