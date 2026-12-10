package wizard

import (
	"maps"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/Decodo/pobear/pkg/provider"
)

func pressRunes(s *tierScreen, text string) {
	for _, r := range text {
		s.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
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

func wantPop(t *testing.T, cmd tea.Cmd) {
	t.Helper()
	if cmd == nil {
		t.Fatal("got a nil command, want one that pops the screen")
	}
	if msg := cmd(); msg != (popScreenMsg{}) {
		t.Fatalf("command produced %T, want popScreenMsg", msg)
	}
}

func TestTierScreenEnterOnLocalSavesAndConfiguresIt(t *testing.T) {
	fc := &fetchConfig{profile: "chrome"}
	done := false
	s := newTierScreen("local", fc, nil, func() { done = true })
	s.Update(tea.WindowSizeMsg{Width: 100, Height: 30})

	s.Update(tea.KeyMsg{Type: tea.KeyRight})
	_, cmd := s.Update(tea.KeyMsg{Type: tea.KeyEnter})

	wantPop(t, cmd)
	if fc.profile != "firefox" {
		t.Errorf("fc.profile = %q, want \"firefox\" (enter must save the shown choice, not cycle to the next one)", fc.profile)
	}
	if !fc.localConfigured {
		t.Error("fc.localConfigured = false after enter on the Local screen, want true")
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

func TestTierScreenEnterOnProxySavesURL(t *testing.T) {
	fc := &fetchConfig{profile: "chrome"}
	s := newTierScreen("proxy", fc, nil, func() {})
	s.Update(tea.WindowSizeMsg{Width: 100, Height: 30})

	pressRunes(s, "http://p.test")
	s.Update(tea.KeyMsg{Type: tea.KeyEnter})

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
		edit  func(s *tierScreen)
	}{
		{"provider change", "provider", func(s *tierScreen) { s.Update(tea.KeyMsg{Type: tea.KeyRight}) }},
		{"template change", "template", func(s *tierScreen) { pressRunes(s, "prod") }},
		{"option edit", "opt.query", func(s *tierScreen) { pressRunes(s, " boots") }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fc := &fetchConfig{
				providerName:    "acme",
				templateName:    "search",
				templateQuery:   "sea",
				providerOptions: map[string]string{"query": "shoes"},
			}
			s := newTierScreen("provider", fc, []*provider.Manifest{templatedManifestFixture(), flatOptionsManifestFixture()}, func() {})
			s.Update(tea.WindowSizeMsg{Width: 100, Height: 30})

			focusTierField(t, s, tt.focus)
			tt.edit(s)
			s.Update(tea.KeyMsg{Type: tea.KeyTab})

			if got := fc.providerOptions["query"]; got != "shoes" {
				t.Errorf("fc.providerOptions[query] = %q while still editing, want \"shoes\" (the screen must not write into the form's map)", got)
			}

			s.Update(tea.KeyMsg{Type: tea.KeyEscape})

			if fc.providerName != "acme" || fc.templateName != "search" || fc.templateQuery != "sea" {
				t.Errorf("after esc got provider=%q template=%q query=%q, want acme/search/sea",
					fc.providerName, fc.templateName, fc.templateQuery)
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

func TestTierScreenViewShowsSaveAndCancelHints(t *testing.T) {
	for _, tier := range []string{"local", "proxy", "provider"} {
		t.Run(tier, func(t *testing.T) {
			s := newTierScreen(tier, &fetchConfig{profile: "chrome"}, []*provider.Manifest{flatOptionsManifestFixture()}, func() {})
			s.Update(tea.WindowSizeMsg{Width: 100, Height: 30})

			view := s.View()
			for _, want := range []string{"enter: save   esc: cancel", "enter save   esc cancel"} {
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

func TestTierScreenEnterAfterProviderChangeSavesTheNewProviderAndItsShownOptions(t *testing.T) {
	fc := &fetchConfig{
		providerName:    "acme",
		templateName:    "search",
		templateQuery:   "sea",
		providerOptions: map[string]string{"query": "shoes"},
	}
	s := newTierScreen("provider", fc, []*provider.Manifest{templatedManifestFixture(), flatOptionsManifestFixture()}, func() {})
	s.Update(tea.WindowSizeMsg{Width: 100, Height: 30})

	focusTierField(t, s, "provider")
	s.Update(tea.KeyMsg{Type: tea.KeyRight})
	_, cmd := s.Update(tea.KeyMsg{Type: tea.KeyEnter})

	wantPop(t, cmd)
	if fc.providerName != "decodo" || fc.templateName != "" || fc.templateQuery != "" {
		t.Errorf("after enter got provider=%q template=%q query=%q, want decodo with no template",
			fc.providerName, fc.templateName, fc.templateQuery)
	}
	if want := map[string]string{"headless": "html", "geo": ""}; !maps.Equal(fc.providerOptions, want) {
		t.Errorf("fc.providerOptions = %v after enter, want decodo's shown values %v", fc.providerOptions, want)
	}
}
