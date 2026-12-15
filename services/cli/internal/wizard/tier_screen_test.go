package wizard

import (
	"maps"
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/Decodo/pobear/pkg/provider"
)

func pressRunes(m tea.Model, text string) {
	for _, r := range text {
		m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
}

func openPicker(t *testing.T, s *tierScreen, key tea.KeyMsg) *listPicker {
	t.Helper()
	_, cmd := s.Update(key)
	if cmd == nil {
		t.Fatalf("%s on the %s row returned no command, want a pushed picker", key, s.fields[s.cursor].name)
	}
	push, ok := cmd().(pushScreenMsg)
	if !ok {
		t.Fatalf("%s on the %s row produced %T, want pushScreenMsg", key, s.fields[s.cursor].name, cmd())
	}
	p, ok := push.screen.(*listPicker)
	if !ok {
		t.Fatalf("pushed screen is %T, want *listPicker", push.screen)
	}
	return p
}

func pickProviderViaPicker(t *testing.T, s *tierScreen, filter string) {
	t.Helper()
	focusTierField(t, s, "provider")
	p := openPicker(t, s, tea.KeyMsg{Type: tea.KeyEnter})
	pressRunes(p, filter)
	p.Update(tea.KeyMsg{Type: tea.KeyEnter})
}

func pickViaPicker(t *testing.T, s *tierScreen, filter string) {
	t.Helper()
	focusTierField(t, s, "template")
	p := openPicker(t, s, tea.KeyMsg{Type: tea.KeyEnter})
	pressRunes(p, filter)
	p.Update(tea.KeyMsg{Type: tea.KeyEnter})
}

func focusTierField(t *testing.T, s *tierScreen, name string) {
	t.Helper()
	for i, fld := range s.fields {
		if fld.name == name {
			s.cursor = i
			s.refocus()
			return
		}
	}
	t.Fatalf("no %q field on the %s screen, got %v", name, s.tier, fieldNames(s.fields))
}

func saveTierScreen(t *testing.T, s *tierScreen) {
	t.Helper()
	focusTierField(t, s, saveChangesAction)
	_, cmd := s.Update(tea.KeyMsg{Type: tea.KeyEnter})
	wantPop(t, cmd)
}

func withButtons(names ...string) []string {
	return append(names, saveChangesAction, clearAction, closeAction)
}

func wantPop(t *testing.T, cmd tea.Cmd) {
	t.Helper()
	if cmd == nil {
		t.Fatal("got a nil command, want one that pops the screen")
	}
	if msg := cmd(); msg != (popScreenMsg{}) {
		t.Fatalf("command produced %T, want popScreenMsg", msg)
	}
}

func TestTierScreenSaveChangesOnLocalSavesAndConfiguresIt(t *testing.T) {
	fc := &fetchConfig{profile: "chrome"}
	done := false
	s := newTierScreen("local", fc, nil, func() { done = true })
	s.Update(tea.WindowSizeMsg{Width: 100, Height: 30})

	s.Update(tea.KeyMsg{Type: tea.KeyRight})
	s.Update(tea.KeyMsg{Type: tea.KeyRight})
	saveTierScreen(t, s)

	if fc.profile != "firefox" {
		t.Errorf("fc.profile = %q, want \"firefox\" (off → chrome → firefox)", fc.profile)
	}
	if !fc.localConfigured {
		t.Error("fc.localConfigured = false after Save changes on the Local screen, want true")
	}
	if !done {
		t.Error("onDone was not called")
	}
}

func TestTierScreenEscOnLocalDiscardsChanges(t *testing.T) {
	fc := &fetchConfig{profile: "chrome"}
	done := false
	s := newTierScreen("local", fc, nil, func() { done = true })
	s.Update(tea.WindowSizeMsg{Width: 100, Height: 30})

	s.Update(tea.KeyMsg{Type: tea.KeyRight})
	_, cmd := s.Update(tea.KeyMsg{Type: tea.KeyEscape})

	wantPop(t, cmd)
	if fc.profile != "chrome" {
		t.Errorf("fc.profile = %q after esc, want the previous \"chrome\"", fc.profile)
	}
	if fc.localConfigured {
		t.Error("fc.localConfigured = true after esc on the Local screen, want false")
	}
	if done {
		t.Error("onDone was called on esc, want it called only when changes are saved")
	}
}

func TestTierScreenSaveChangesOnProxySavesURL(t *testing.T) {
	fc := &fetchConfig{profile: "chrome"}
	s := newTierScreen("proxy", fc, nil, func() {})
	s.Update(tea.WindowSizeMsg{Width: 100, Height: 30})

	pressRunes(s, "http://p.test")
	saveTierScreen(t, s)

	if fc.proxyURL != "http://p.test" {
		t.Fatalf("fc.proxyURL = %q, want %q", fc.proxyURL, "http://p.test")
	}
	if fc.localConfigured {
		t.Fatal("fc.localConfigured = true after only ever opening the Proxy screen, want false")
	}
}

func TestTierScreenEscOnProxyDiscardsURLAfterMovingBetweenFields(t *testing.T) {
	fc := &fetchConfig{profile: "chrome", proxyURL: "http://old.test"}
	s := newTierScreen("proxy", fc, nil, func() {})
	s.Update(tea.WindowSizeMsg{Width: 100, Height: 30})

	pressRunes(s, "/new")
	s.Update(tea.KeyMsg{Type: tea.KeyTab})
	s.Update(tea.KeyMsg{Type: tea.KeyRight})
	s.Update(tea.KeyMsg{Type: tea.KeyEscape})

	if fc.proxyURL != "http://old.test" {
		t.Errorf("fc.proxyURL = %q after esc, want the previous %q", fc.proxyURL, "http://old.test")
	}
	if fc.profile != "chrome" {
		t.Errorf("fc.profile = %q after esc, want the previous \"chrome\"", fc.profile)
	}
}

func TestTierScreenEscOnProviderKeepsPreviousProviderTemplateAndOptions(t *testing.T) {
	tests := []struct {
		name  string
		focus string
		edit  func(t *testing.T, s *tierScreen)
	}{
		{"provider change", "provider", func(t *testing.T, s *tierScreen) { pickProviderViaPicker(t, s, "decodo") }},
		{"template change", "template", func(t *testing.T, s *tierScreen) { pickViaPicker(t, s, "prod") }},
		{"option edit", "opt.query", func(_ *testing.T, s *tierScreen) { pressRunes(s, " boots") }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fc := &fetchConfig{
				providerName:    "acme",
				templateName:    "search",
				providerOptions: map[string]string{"query": "shoes"},
			}
			s := newTierScreen("provider", fc, []*provider.Manifest{templatedManifestFixture(), flatOptionsManifestFixture()}, func() {})
			s.Update(tea.WindowSizeMsg{Width: 100, Height: 30})

			focusTierField(t, s, tt.focus)
			tt.edit(t, s)
			s.Update(tea.KeyMsg{Type: tea.KeyTab})

			if got := fc.providerOptions["query"]; got != "shoes" {
				t.Errorf("fc.providerOptions[query] = %q while still editing, want \"shoes\" (the screen must not write into the form's map)", got)
			}

			s.Update(tea.KeyMsg{Type: tea.KeyEscape})

			if fc.providerName != "acme" || fc.templateName != "search" {
				t.Errorf("after esc got provider=%q template=%q, want acme/search",
					fc.providerName, fc.templateName)
			}
			if want := map[string]string{"query": "shoes"}; !maps.Equal(fc.providerOptions, want) {
				t.Errorf("fc.providerOptions = %v after esc, want %v", fc.providerOptions, want)
			}
		})
	}
}

func TestTierScreenProviderOpenedThenEscDoesNotConfigureAProvider(t *testing.T) {
	fc := &fetchConfig{}
	manifests := []*provider.Manifest{{Name: "acme"}, {Name: "decodo"}}
	s := newTierScreen("provider", fc, manifests, func() {})
	s.Update(tea.WindowSizeMsg{Width: 100, Height: 30})

	s.Update(tea.KeyMsg{Type: tea.KeyEscape})

	if fc.providerName != "" {
		t.Fatalf("fc.providerName = %q after opening and leaving the Provider screen untouched, want \"\"", fc.providerName)
	}
}

func TestTierScreenViewRendersItsTitle(t *testing.T) {
	fc := &fetchConfig{profile: "chrome"}
	s := newTierScreen("proxy", fc, nil, func() {})
	s.Update(tea.WindowSizeMsg{Width: 100, Height: 30})

	if !strings.Contains(s.View(), "Proxy") {
		t.Fatalf("View() = %q, want it to contain the tier title \"Proxy\"", s.View())
	}
}

func TestTierScreenViewShowsButtonsAndHints(t *testing.T) {
	for _, tier := range []string{"local", "proxy", "provider"} {
		t.Run(tier, func(t *testing.T) {
			s := newTierScreen(tier, &fetchConfig{profile: "chrome", providerName: "decodo"}, []*provider.Manifest{flatOptionsManifestFixture()}, func() {})
			s.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
			if tier == "provider" {
				focusTierField(t, s, "opt.headless")
			}

			view := s.View()
			for _, want := range []string{"[ Save changes ]", "[ Close ]", "─ esc: cancel ─", tierScreenFooterHint} {
				if !strings.Contains(view, want) {
					t.Errorf("View() = %q, want it to contain %q", view, want)
				}
			}
			for _, unwanted := range []string{"esc: back", "enter edit"} {
				if strings.Contains(view, unwanted) {
					t.Errorf("View() = %q, want it NOT to contain the main form's %q", view, unwanted)
				}
			}
		})
	}
}

func TestTierScreenSaveAfterProviderChangeSavesTheNewProviderAndItsShownOptions(t *testing.T) {
	fc := &fetchConfig{
		providerName:    "acme",
		templateName:    "search",
		providerOptions: map[string]string{"query": "shoes"},
	}
	s := newTierScreen("provider", fc, []*provider.Manifest{templatedManifestFixture(), flatOptionsManifestFixture()}, func() {})
	s.Update(tea.WindowSizeMsg{Width: 100, Height: 30})

	pickProviderViaPicker(t, s, "decodo")
	saveTierScreen(t, s)

	if fc.providerName != "decodo" || fc.templateName != "" {
		t.Errorf("after Save changes got provider=%q template=%q, want decodo with no template",
			fc.providerName, fc.templateName)
	}
	if want := map[string]string{"headless": "html", "geo": ""}; !maps.Equal(fc.providerOptions, want) {
		t.Errorf("fc.providerOptions = %v after enter, want decodo's shown values %v", fc.providerOptions, want)
	}
}

func threeTemplateManifest() *provider.Manifest {
	return &provider.Manifest{
		Name: "acme",
		Templates: []provider.Template{
			{Name: "page", Default: true, Options: []provider.Option{{Name: "geo", Type: "string"}}},
			{Name: "product", Options: []provider.Option{{Name: "domain", Type: "string"}}},
			{Name: "search", Input: provider.InputQuery, Options: []provider.Option{{Name: "geo", Type: "string"}}},
		},
	}
}

func TestTierScreenTemplateRowKeysOpenThePicker(t *testing.T) {
	tests := []struct {
		name       string
		key        tea.KeyMsg
		wantFilter string
	}{
		{"enter", tea.KeyMsg{Type: tea.KeyEnter}, ""},
		{"right", tea.KeyMsg{Type: tea.KeyRight}, ""},
		{"typing", tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'p'}}, "p"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fc := &fetchConfig{providerName: "acme", templateName: "product"}
			s := newTierScreen("provider", fc, []*provider.Manifest{threeTemplateManifest()}, func() {})
			focusTierField(t, s, "template")

			p := openPicker(t, s, tt.key)

			if got := p.filter.Value(); got != tt.wantFilter {
				t.Errorf("picker filter = %q, want %q", got, tt.wantFilter)
			}
			if got := namesOf(p.items); !slices.Equal(got, []string{"page", "product", "search"}) {
				t.Errorf("picker templates = %v, want acme's three", got)
			}
			if tt.wantFilter == "" && highlighted(p) != "product" {
				t.Errorf("highlighted = %q, want the current template product", highlighted(p))
			}
			if fc.templateName != "product" {
				t.Errorf("fc.templateName = %q, want product (opening the picker must not save the screen)", fc.templateName)
			}
		})
	}
}

func TestTierScreenSpaceOnTheTemplateRowDoesNotOpenThePicker(t *testing.T) {
	s := newTierScreen("provider", &fetchConfig{providerName: "acme"}, []*provider.Manifest{threeTemplateManifest()}, func() {})
	focusTierField(t, s, "template")

	_, cmd := s.Update(tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}})

	if cmd != nil {
		t.Errorf("space on the template row returned %T, want no command", cmd())
	}
}

func TestTierScreenPickingATemplateRebuildsOptionsAndMovesToTheNextRow(t *testing.T) {
	fc := &fetchConfig{providerName: "acme", templateName: "page", providerOptions: map[string]string{"geo": "us"}}
	s := newTierScreen("provider", fc, []*provider.Manifest{threeTemplateManifest()}, func() {})

	pickViaPicker(t, s, "prod")

	if s.draft.templateName != "product" {
		t.Errorf("draft.templateName = %q, want product", s.draft.templateName)
	}
	if s.draft.providerOptions != nil {
		t.Errorf("draft.providerOptions = %v, want nil (a new template starts from its own defaults)", s.draft.providerOptions)
	}
	if got := fieldNames(s.fields); !slices.Equal(got, withButtons("provider", "template", "opt.domain")) {
		t.Errorf("fields = %v, want product's domain option", got)
	}
	if got := s.fields[s.cursor].name; got != "opt.domain" {
		t.Errorf("cursor on %q after the pick, want opt.domain (the row after template)", got)
	}
	if fc.templateName != "page" || fc.providerOptions["geo"] != "us" {
		t.Errorf("form config changed to %q %v before enter, want page map[geo:us]", fc.templateName, fc.providerOptions)
	}

	saveTierScreen(t, s)
	if fc.templateName != "product" {
		t.Errorf("after Save changes fc.templateName = %q, want product saved", fc.templateName)
	}
}

func TestTierScreenPickingTheSameTemplateKeepsOptionValues(t *testing.T) {
	fc := &fetchConfig{providerName: "acme", templateName: "page", providerOptions: map[string]string{"geo": "us"}}
	s := newTierScreen("provider", fc, []*provider.Manifest{threeTemplateManifest()}, func() {})

	pickViaPicker(t, s, "page")

	geo, ok := findField(s.fields, "opt.geo")
	if !ok || geo.value() != "us" {
		t.Errorf("opt.geo after re-picking page = %q (found %v), want us kept", geo.value(), ok)
	}
}

func TestTierScreenPickingATemplateWithNoOptionsMovesToSaveChanges(t *testing.T) {
	m := &provider.Manifest{
		Name:      "acme",
		Templates: []provider.Template{{Name: "page", Default: true}, {Name: "bare"}},
	}
	s := newTierScreen("provider", &fetchConfig{providerName: "acme"}, []*provider.Manifest{m}, func() {})

	pickViaPicker(t, s, "bare")

	if got := s.fields[s.cursor].name; got != saveChangesAction {
		t.Errorf("cursor on %q after picking a template with no options, want %s", got, saveChangesAction)
	}
}

func TestCrawlFormTemplatePickerListsOnlyURLTemplates(t *testing.T) {
	f := newCrawlForm([]*provider.Manifest{threeTemplateManifest()}, t.Context(), "", "")
	f.state.providerName = "acme"
	s := newTierScreen("provider", &f.state.fetchConfig, f.providerManifests, f.rebuild)
	focusTierField(t, s, "template")

	p := openPicker(t, s, tea.KeyMsg{Type: tea.KeyEnter})

	if got := namesOf(p.items); !slices.Equal(got, []string{"page", "product"}) {
		t.Errorf("crawl picker templates = %v, want [page product] (no query templates)", got)
	}
}

func TestTierScreenFooterOnTheTemplateRowSaysEnterChooses(t *testing.T) {
	s := newTierScreen("provider", &fetchConfig{providerName: "acme"}, []*provider.Manifest{threeTemplateManifest()}, func() {})
	s.Update(tea.WindowSizeMsg{Width: 100, Height: 30})

	focusTierField(t, s, "template")
	if view := s.View(); !strings.Contains(view, templateRowFooterHint) || strings.Contains(view, tierScreenFooterHint) {
		t.Errorf("View() on the template row = %q, want the footer %q only", view, templateRowFooterHint)
	}

	focusTierField(t, s, "opt.geo")
	if view := s.View(); !strings.Contains(view, tierScreenFooterHint) {
		t.Errorf("View() on an option row = %q, want the footer %q", view, tierScreenFooterHint)
	}
}

func providerScreen(fc *fetchConfig) *tierScreen {
	return newTierScreen("provider", fc, []*provider.Manifest{threeTemplateManifest(), flatOptionsManifestFixture()}, func() {})
}

func TestTierScreenProviderRowKeysOpenThePicker(t *testing.T) {
	tests := []struct {
		name       string
		key        tea.KeyMsg
		wantFilter string
	}{
		{"enter", tea.KeyMsg{Type: tea.KeyEnter}, ""},
		{"right", tea.KeyMsg{Type: tea.KeyRight}, ""},
		{"typing", tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'d'}}, "d"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fc := &fetchConfig{providerName: "acme", templateName: "product"}
			s := providerScreen(fc)
			focusTierField(t, s, "provider")

			p := openPicker(t, s, tt.key)

			if p.title != "Provider" {
				t.Errorf("picker title = %q, want Provider", p.title)
			}
			if got := p.filter.Value(); got != tt.wantFilter {
				t.Errorf("picker filter = %q, want %q", got, tt.wantFilter)
			}
			if tt.wantFilter == "" && highlighted(p) != "acme" {
				t.Errorf("highlighted = %q, want the current provider acme", highlighted(p))
			}
			if fc.providerName != "acme" || fc.templateName != "product" {
				t.Errorf("form config = %q/%q, want acme/product (opening the picker must not save)", fc.providerName, fc.templateName)
			}
		})
	}
}

func TestTierScreenProviderPickerListsInstalledProviders(t *testing.T) {
	for _, current := range []string{"", "acme"} {
		t.Run("current="+current, func(t *testing.T) {
			s := providerScreen(&fetchConfig{providerName: current})
			focusTierField(t, s, "provider")

			p := openPicker(t, s, tea.KeyMsg{Type: tea.KeyEnter})

			if got := namesOf(p.items); !slices.Equal(got, []string{"acme", "decodo"}) {
				t.Errorf("picker items = %v, want [acme decodo]", got)
			}
			if got := p.countLine(0, len(p.matches)); got != "2 providers" {
				t.Errorf("count line = %q, want \"2 providers\"", got)
			}
		})
	}
}

func TestTierScreenPickingAProviderShowsItsFieldsAndMovesToTemplate(t *testing.T) {
	fc := &fetchConfig{}
	s := providerScreen(fc)
	if got := fieldNames(s.fields); !slices.Equal(got, withButtons("provider")) {
		t.Fatalf("fields before picking = %v, want only provider (no phantom template or options)", got)
	}

	pickProviderViaPicker(t, s, "acme")

	if got := fieldNames(s.fields); !slices.Equal(got, withButtons("provider", "template", "opt.geo")) {
		t.Errorf("fields = %v, want acme's template and default-template options", got)
	}
	if got := s.fields[s.cursor].name; got != "template" {
		t.Errorf("cursor on %q after picking a provider, want template", got)
	}
	if s.draft.providerName != "acme" || fc.providerName != "" {
		t.Errorf("draft provider %q, form provider %q; want acme in the draft only", s.draft.providerName, fc.providerName)
	}
}

func TestTierScreenPickingTheSameProviderKeepsTemplateAndOptions(t *testing.T) {
	s := providerScreen(&fetchConfig{providerName: "acme", templateName: "product", providerOptions: map[string]string{"domain": "example.test"}})

	pickProviderViaPicker(t, s, "acme")

	if s.draft.templateName != "product" {
		t.Errorf("draft.templateName = %q, want product kept", s.draft.templateName)
	}
	if domain, ok := findField(s.fields, "opt.domain"); !ok || domain.value() != "example.test" {
		t.Errorf("opt.domain = %q (found %v), want example.test kept", domain.value(), ok)
	}
}

func TestTierScreenProviderRowWithNoManifestsSwallowsKeys(t *testing.T) {
	fc := &fetchConfig{}
	s := newTierScreen("provider", fc, nil, func() {})

	for _, key := range []tea.KeyMsg{{Type: tea.KeyEnter}, {Type: tea.KeyRight}, {Type: tea.KeyRunes, Runes: []rune{'a'}}} {
		if _, cmd := s.Update(key); cmd != nil {
			t.Errorf("%s with no providers returned %T, want no command", key, cmd())
		}
	}
}

func TestTierScreenTemplateRowWithAnUnknownProviderSwallowsEnter(t *testing.T) {
	fc := &fetchConfig{providerName: "acme"}
	s := providerScreen(fc)
	focusTierField(t, s, "template")
	s.manifests = []*provider.Manifest{flatOptionsManifestFixture()}

	if _, cmd := s.Update(tea.KeyMsg{Type: tea.KeyEnter}); cmd != nil {
		t.Errorf("enter on a template row whose provider is gone returned %T, want no command (never save from that row)", cmd())
	}
}

func TestCrawlFormProviderPickerListsOnlyProvidersWithAURLTemplate(t *testing.T) {
	queryOnly := &provider.Manifest{
		Name: "searchonly",
		Templates: []provider.Template{
			{Name: "web", Input: provider.InputQuery},
			{Name: "news", Input: provider.InputQuery},
		},
	}
	f := newCrawlForm([]*provider.Manifest{threeTemplateManifest(), queryOnly}, t.Context(), "", "")
	s := newTierScreen("provider", &f.state.fetchConfig, f.providerManifests, f.rebuild)
	focusTierField(t, s, "provider")

	p := openPicker(t, s, tea.KeyMsg{Type: tea.KeyEnter})

	if got := namesOf(p.items); !slices.Equal(got, []string{"acme"}) {
		t.Errorf("crawl provider picker items = %v, want [acme]", got)
	}
}

func TestTierScreenFooterOnTheProviderRowSaysEnterChooses(t *testing.T) {
	s := providerScreen(&fetchConfig{})
	s.Update(tea.WindowSizeMsg{Width: 100, Height: 30})

	if view := s.View(); !strings.Contains(view, providerRowFooterHint) {
		t.Errorf("View() on the provider row = %q, want the footer %q", view, providerRowFooterHint)
	}
}

func TestTierScreenEnterOnAFieldRowMovesDownWithoutSaving(t *testing.T) {
	tests := []struct {
		tier     string
		fc       fetchConfig
		focus    string
		wantNext string
	}{
		{"local", fetchConfig{profile: "chrome"}, "profile", saveChangesAction},
		{"proxy", fetchConfig{profile: "chrome"}, "proxyURL", "profile"},
		{"provider", fetchConfig{providerName: "decodo"}, "opt.headless", "opt.geo"},
	}
	for _, tt := range tests {
		t.Run(tt.tier, func(t *testing.T) {
			fc := tt.fc
			done := false
			s := newTierScreen(tt.tier, &fc, []*provider.Manifest{flatOptionsManifestFixture()}, func() { done = true })
			focusTierField(t, s, tt.focus)
			before := s.fields[s.cursor].value()

			_, cmd := s.Update(tea.KeyMsg{Type: tea.KeyEnter})

			if cmd != nil {
				t.Errorf("enter on %s returned %T, want no command", tt.focus, cmd())
			}
			if got := s.fields[s.cursor].name; got != tt.wantNext {
				t.Errorf("cursor on %q after enter, want %q", got, tt.wantNext)
			}
			if f, _ := findField(s.fields, tt.focus); f.value() != before {
				t.Errorf("%s changed from %q to %q on enter, want it unchanged (enter must not cycle a choice)", tt.focus, before, f.value())
			}
			if done || fc.localConfigured {
				t.Error("enter on a field row saved the screen")
			}
		})
	}
}

func TestTierScreenEnterKeepsTypedTextForSaveChanges(t *testing.T) {
	fc := &fetchConfig{profile: "chrome"}
	s := newTierScreen("proxy", fc, nil, func() {})

	pressRunes(s, "http://p.test")
	s.Update(tea.KeyMsg{Type: tea.KeyEnter})
	saveTierScreen(t, s)

	if fc.proxyURL != "http://p.test" {
		t.Errorf("fc.proxyURL = %q, want the text typed before enter moved on", fc.proxyURL)
	}
}

func TestTierScreenCloseAndEscLeaveTheConfigUntouched(t *testing.T) {
	tests := []struct {
		name  string
		close func(s *tierScreen) tea.Cmd
	}{
		{"close button", func(s *tierScreen) tea.Cmd {
			focusTierField(t, s, closeAction)
			_, cmd := s.Update(tea.KeyMsg{Type: tea.KeyEnter})
			return cmd
		}},
		{"esc", func(s *tierScreen) tea.Cmd {
			_, cmd := s.Update(tea.KeyMsg{Type: tea.KeyEscape})
			return cmd
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fc := &fetchConfig{providerName: "acme", templateName: "page", providerOptions: map[string]string{"geo": "us"}}
			done := false
			s := newTierScreen("provider", fc, []*provider.Manifest{threeTemplateManifest()}, func() { done = true })
			pickViaPicker(t, s, "product")

			wantPop(t, tt.close(s))

			if fc.templateName != "page" || !maps.Equal(fc.providerOptions, map[string]string{"geo": "us"}) {
				t.Errorf("form config = %q %v, want page map[geo:us] untouched", fc.templateName, fc.providerOptions)
			}
			if done {
				t.Error("onDone was called, want it only on Save changes")
			}
		})
	}
}

func TestTierScreenFooterOnTheButtons(t *testing.T) {
	s := newTierScreen("local", &fetchConfig{profile: "chrome"}, nil, func() {})
	s.Update(tea.WindowSizeMsg{Width: 100, Height: 30})

	for name, want := range map[string]string{saveChangesAction: saveRowFooterHint, closeAction: closeRowFooterHint} {
		focusTierField(t, s, name)
		if view := s.View(); !strings.Contains(view, want) {
			t.Errorf("View() on %s = %q, want the footer %q", name, view, want)
		}
	}
}

func TestTierScreenClearIsAlwaysShown(t *testing.T) {
	for _, tier := range []string{"local", "proxy", "provider"} {
		t.Run(tier, func(t *testing.T) {
			s := newTierScreen(tier, &fetchConfig{profile: "chrome"}, []*provider.Manifest{threeTemplateManifest()}, func() {})

			names := fieldNames(s.fields)
			if !slices.Equal(names[len(names)-3:], []string{saveChangesAction, clearAction, closeAction}) {
				t.Errorf("buttons = %v, want Save changes, Clear, Close", names[len(names)-3:])
			}
		})
	}
}

func clearTierScreen(t *testing.T, s *tierScreen) {
	t.Helper()
	focusTierField(t, s, clearAction)
	if _, cmd := s.Update(tea.KeyMsg{Type: tea.KeyEnter}); cmd != nil {
		t.Fatalf("Clear returned %T, want no command (it stays on the screen)", cmd())
	}
}

func TestTierScreenClearEmptiesTheScreenAndSaveChangesApplies(t *testing.T) {
	configured := fetchConfig{
		localConfigured: true,
		profile:         "firefox",
		proxyURL:        "http://p.test",
		providerName:    "acme",
		templateName:    "product",
		providerOptions: map[string]string{"domain": "example.test"},
	}
	tests := []struct {
		tier       string
		wantFields []string
		wantFirst  string
		want       fetchConfig
	}{
		{"local", withButtons("profile"), "off",
			fetchConfig{profile: "firefox", proxyURL: "http://p.test", providerName: "acme", templateName: "product", providerOptions: map[string]string{"domain": "example.test"}}},
		{"proxy", withButtons("proxyURL", "profile"), "",
			fetchConfig{localConfigured: true, profile: "firefox", providerName: "acme", templateName: "product", providerOptions: map[string]string{"domain": "example.test"}}},
		{"provider", withButtons("provider"), "",
			fetchConfig{localConfigured: true, profile: "firefox", proxyURL: "http://p.test"}},
	}
	for _, tt := range tests {
		t.Run(tt.tier, func(t *testing.T) {
			fc := configured
			fc.providerOptions = maps.Clone(configured.providerOptions)
			s := newTierScreen(tt.tier, &fc, []*provider.Manifest{threeTemplateManifest()}, func() {})

			clearTierScreen(t, s)

			if got := fieldNames(s.fields); !slices.Equal(got, tt.wantFields) {
				t.Errorf("fields after Clear = %v, want %v", got, tt.wantFields)
			}
			if s.cursor != 0 || s.fields[0].value() != tt.wantFirst {
				t.Errorf("after Clear cursor %d on %q = %q, want 0 on the first row showing %q", s.cursor, s.fields[0].name, s.fields[0].value(), tt.wantFirst)
			}
			if !fc.tierConfigured(tt.tier) {
				t.Fatalf("the form's %s tier was unset by Clear alone, want it unchanged until Save changes", tt.tier)
			}

			saveTierScreen(t, s)

			if fc.localConfigured != tt.want.localConfigured || fc.profile != tt.want.profile || fc.proxyURL != tt.want.proxyURL ||
				fc.providerName != tt.want.providerName || fc.templateName != tt.want.templateName || !maps.Equal(fc.providerOptions, tt.want.providerOptions) {
				t.Errorf("after Clear + Save changes on %s got %+v, want %+v", tt.tier, fc, tt.want)
			}
		})
	}
}

func TestTierScreenClearThenCloseKeepsTheSavedTier(t *testing.T) {
	fc := &fetchConfig{providerName: "acme", templateName: "product"}
	s := providerScreen(fc)

	clearTierScreen(t, s)
	focusTierField(t, s, closeAction)
	_, cmd := s.Update(tea.KeyMsg{Type: tea.KeyEnter})

	wantPop(t, cmd)
	if fc.providerName != "acme" || fc.templateName != "product" {
		t.Errorf("after Clear + Close got %q/%q, want acme/product kept", fc.providerName, fc.templateName)
	}
}

func TestTierScreenLocalOffAfterSaveUnsetsLocalButKeepsTheProfile(t *testing.T) {
	fc := &fetchConfig{profile: "safari", localConfigured: true}
	s := newTierScreen("local", fc, nil, func() {})

	for range 3 {
		s.Update(tea.KeyMsg{Type: tea.KeyLeft})
	}
	if got := s.fields[0].value(); got != localOff {
		t.Fatalf("profile after ←×3 from safari = %q, want off", got)
	}
	saveTierScreen(t, s)

	if fc.localConfigured || fc.profile != "safari" {
		t.Errorf("got localConfigured=%v profile=%q, want false and safari kept for Proxy", fc.localConfigured, fc.profile)
	}
}

func TestTierScreenFooterOnClear(t *testing.T) {
	s := newTierScreen("local", &fetchConfig{profile: "chrome", localConfigured: true}, nil, func() {})
	s.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	focusTierField(t, s, clearAction)

	if view := s.View(); !strings.Contains(view, clearRowFooterHint) || !strings.Contains(view, "[ Clear ]") {
		t.Errorf("View() on Clear = %q, want the button and the footer %q", view, clearRowFooterHint)
	}
}

func TestTierScreenUnsavedChangesHint(t *testing.T) {
	tests := []struct {
		name string
		tier string
		fc   fetchConfig
		edit func(t *testing.T, s *tierScreen)
		want bool
	}{
		{"fresh local", "local", fetchConfig{profile: "chrome"}, func(*testing.T, *tierScreen) {}, false},
		{"fresh proxy", "proxy", fetchConfig{profile: "chrome", proxyURL: "http://p.test"}, func(*testing.T, *tierScreen) {}, false},
		{"fresh provider with no stored options", "provider", fetchConfig{providerName: "acme"}, func(*testing.T, *tierScreen) {}, false},
		{"fresh unset provider", "provider", fetchConfig{}, func(*testing.T, *tierScreen) {}, false},
		{"choice changed", "local", fetchConfig{profile: "chrome"}, func(_ *testing.T, s *tierScreen) {
			s.Update(tea.KeyMsg{Type: tea.KeyRight})
		}, true},
		{"choice changed and back", "local", fetchConfig{profile: "chrome"}, func(_ *testing.T, s *tierScreen) {
			s.Update(tea.KeyMsg{Type: tea.KeyRight})
			s.Update(tea.KeyMsg{Type: tea.KeyLeft})
		}, false},
		{"text typed, still on the row", "proxy", fetchConfig{profile: "chrome"}, func(_ *testing.T, s *tierScreen) {
			pressRunes(s, "http://x.test")
		}, true},
		{"template picked", "provider", fetchConfig{providerName: "acme"}, func(t *testing.T, s *tierScreen) {
			pickViaPicker(t, s, "product")
		}, true},
		{"clear on a configured tier", "proxy", fetchConfig{profile: "chrome", proxyURL: "http://p.test"}, func(t *testing.T, s *tierScreen) {
			clearTierScreen(t, s)
		}, true},
		{"clear on an unset tier", "provider", fetchConfig{}, func(t *testing.T, s *tierScreen) {
			clearTierScreen(t, s)
		}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fc := tt.fc
			s := newTierScreen(tt.tier, &fc, []*provider.Manifest{threeTemplateManifest()}, func() {})
			s.Update(tea.WindowSizeMsg{Width: 100, Height: 30})

			tt.edit(t, s)

			view := s.View()
			if got := strings.Contains(view, tierScreenDirtyBackHint); got != tt.want {
				t.Errorf("unsaved hint shown = %v, want %v; view:\n%s", got, tt.want, view)
			}
			if !tt.want && !strings.Contains(view, tierScreenBackHint) {
				t.Errorf("view = %q, want the plain %q hint", view, tierScreenBackHint)
			}
		})
	}
}

func TestTierScreenUnsavedCheckLeavesTheDraftAlone(t *testing.T) {
	fc := &fetchConfig{providerName: "acme", templateName: "product", providerOptions: map[string]string{"domain": "old.test"}}
	s := providerScreen(fc)
	focusTierField(t, s, "opt.domain")
	pressRunes(s, "x")
	before := maps.Clone(s.draft.providerOptions)

	_ = s.View()

	if !maps.Equal(s.draft.providerOptions, before) || !maps.Equal(fc.providerOptions, map[string]string{"domain": "old.test"}) {
		t.Errorf("after View draft=%v target=%v, want both unchanged", s.draft.providerOptions, fc.providerOptions)
	}
}
