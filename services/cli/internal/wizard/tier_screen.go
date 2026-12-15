package wizard

import (
	"maps"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/Decodo/pobear/pkg/provider"
	"github.com/Decodo/pobear/services/cli/internal/providerator"
)

const (
	tierScreenBackHint      = "esc: cancel"
	tierScreenDirtyBackHint = "unsaved changes · esc: discard"
	tierScreenFooterHint    = "↑/↓ move   ←/→ change   enter next   esc cancel"
	providerRowFooterHint   = "↑/↓ move   enter choose provider   esc cancel"
	templateRowFooterHint   = "↑/↓ move   enter choose template   esc cancel"
	saveRowFooterHint       = "↑/↓ move   enter save changes   esc cancel"
	clearRowFooterHint      = "↑/↓ move   enter clear   esc cancel"
	closeRowFooterHint      = "↑/↓ move   enter close   esc cancel"
	saveChangesAction       = "saveChanges"
	clearAction             = "clear"
	closeAction             = "close"
)

func tierScreenTitle(tier string) string {
	switch tier {
	case "local":
		return "Local"
	case "proxy":
		return "Proxy"
	default:
		return "Provider"
	}
}

func tierScreenFields(tier string, fc fetchConfig, manifests []*provider.Manifest) []field {
	var fields []field
	switch tier {
	case "local":
		fields = localTierFields(fc)
	case "proxy":
		fields = proxyTierFields(fc)
	default:
		fields = providerTierFields(fc, manifests)
	}
	return append(fields,
		field{name: saveChangesAction, label: "[ Save changes ]", kind: fieldChoice, options: []string{""}},
		field{name: clearAction, label: "[ Clear ]", kind: fieldChoice, options: []string{""}},
		field{name: closeAction, label: "[ Close ]", kind: fieldChoice, options: []string{""}},
	)
}

type tierScreen struct {
	tier      string
	target    *fetchConfig
	draft     fetchConfig
	baseline  fetchConfig
	manifests []*provider.Manifest
	onDone    func()

	fields        []field
	cursor        int
	width, height int
}

func newTierScreen(tier string, fc *fetchConfig, manifests []*provider.Manifest, onDone func()) *tierScreen {
	draft := *fc
	draft.providerOptions = maps.Clone(fc.providerOptions)
	s := &tierScreen{tier: tier, target: fc, draft: draft, manifests: manifests, onDone: onDone}
	s.rebuild()
	s.baseline = s.synced()
	return s
}

func (s *tierScreen) synced() fetchConfig {
	snap := *s
	snap.draft.providerOptions = maps.Clone(s.draft.providerOptions)
	snap.syncToDraft()
	return snap.draft
}

func (s *tierScreen) dirty() bool {
	return !s.synced().equal(s.baseline)
}

func (s *tierScreen) rebuild() {
	focusedName := ""
	if len(s.fields) > 0 && s.cursor < len(s.fields) {
		focusedName = s.fields[s.cursor].name
	}

	s.fields = tierScreenFields(s.tier, s.draft, s.manifests)

	newCursor := 0
	for i, fld := range s.fields {
		if fld.name == focusedName {
			newCursor = i
			break
		}
	}
	s.cursor = newCursor
	s.refocus()
}

func (s *tierScreen) refocus() {
	for i := range s.fields {
		if i == s.cursor {
			s.fields[i] = s.fields[i].focus()
		} else {
			s.fields[i] = s.fields[i].blur()
		}
	}
}

func (s *tierScreen) syncToDraft() {
	skipOptions := s.tier == "provider" && syncProviderOrTemplateChanged(s.fields, &s.draft)

	for _, fld := range s.fields {
		switch {
		case fld.name == "profile" && s.tier == "local":
			s.draft.localConfigured = fld.value() != localOff
			s.draft.profile = fld.value()
			if !s.draft.localConfigured {
				s.draft.profile = s.target.profile
			}
		case fld.name == "profile":
			s.draft.profile = fld.value()
		case fld.name == "proxyURL":
			s.draft.proxyURL = fld.value()
		case fld.name == "provider" || fld.name == "template":
		case strings.HasPrefix(fld.name, "opt."):
			if skipOptions {
				continue
			}
			if s.draft.providerOptions == nil {
				s.draft.providerOptions = map[string]string{}
			}
			s.draft.providerOptions[strings.TrimPrefix(fld.name, "opt.")] = fld.value()
		}
	}
}

func (s *tierScreen) Init() tea.Cmd { return nil }

func (s *tierScreen) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		s.width, s.height = msg.Width, msg.Height
		return s, nil

	case tea.KeyMsg:
		if cmd, ok := s.openPicker(msg); ok {
			return s, cmd
		}
		switch msg.String() {
		case "enter":
			return s, s.enter()
		case "esc":
			return s, popScreen()
		case "up", "down":
			if s.cursor < len(s.fields) && s.fields[s.cursor].capturesVerticalNav(msg.String()) {
				current := s.fields[s.cursor]
				updated, changed := current.update(msg)
				s.fields[s.cursor] = updated
				if changed && current.isStructural() {
					s.syncToDraft()
					s.rebuild()
				}
				return s, nil
			}
			s.syncToDraft()
			if msg.String() == "up" {
				s.cursor = (s.cursor - 1 + len(s.fields)) % len(s.fields)
			} else {
				s.cursor = (s.cursor + 1) % len(s.fields)
			}
			s.refocus()
			return s, nil
		case "tab":
			s.syncToDraft()
			s.cursor = (s.cursor + 1) % len(s.fields)
			s.refocus()
			return s, nil
		}

		if s.cursor < len(s.fields) {
			current := s.fields[s.cursor]
			updated, changed := current.update(msg)
			s.fields[s.cursor] = updated
			if changed && current.isStructural() {
				s.syncToDraft()
				s.rebuild()
			}
		}
		return s, nil
	}
	return s, nil
}

func (s *tierScreen) openPicker(key tea.KeyMsg) (tea.Cmd, bool) {
	if s.cursor >= len(s.fields) {
		return nil, false
	}
	row := s.fields[s.cursor].name
	if row != "provider" && row != "template" {
		return nil, false
	}
	filter := ""
	switch key.Type {
	case tea.KeyEnter, tea.KeyRight:
	case tea.KeyRunes:
		filter = string(key.Runes)
	default:
		return nil, false
	}

	s.syncToDraft()
	if row == "provider" {
		return s.providerPicker(filter), true
	}
	return s.templatePicker(filter), true
}

func (s *tierScreen) providerPicker(filter string) tea.Cmd {
	if len(s.manifests) == 0 {
		return nil
	}
	items := make([]pickerItem, len(s.manifests))
	for i, m := range s.manifests {
		items[i] = pickerItem{name: m.Name}
	}
	return pushScreen(newListPicker("Provider", providersNoun, items, s.draft.providerName, filter, s.pickProvider))
}

func (s *tierScreen) templatePicker(filter string) tea.Cmd {
	m, ok := providerator.Lookup(s.manifests, s.draft.providerName)
	if !ok {
		return nil
	}
	current := effectiveTemplateName(m, s.draft.templateName)
	return pushScreen(newListPicker("Template", templatesNoun, templateItems(m.Templates), current, filter, s.pickTemplate))
}

func (s *tierScreen) pickProvider(name string) {
	if name != s.draft.providerName {
		s.draft.providerName = name
		s.draft.templateName = ""
		s.draft.providerOptions = nil
	}
	s.rebuild()
	s.moveToNextRow()
}

func (s *tierScreen) pickTemplate(name string) {
	if name != s.draft.templateName {
		s.draft.templateName = name
		s.draft.providerOptions = nil
	}
	s.rebuild()
	s.moveToNextRow()
}

func (s *tierScreen) moveToNextRow() {
	s.cursor = (s.cursor + 1) % len(s.fields)
	s.refocus()
}

func (s *tierScreen) enter() tea.Cmd {
	if s.cursor >= len(s.fields) {
		return nil
	}
	switch s.fields[s.cursor].name {
	case saveChangesAction:
		s.syncToDraft()
		*s.target = s.draft
		s.onDone()
		return popScreen()
	case clearAction:
		s.draft.clearTier(s.tier)
		s.rebuild()
		s.cursor = 0
		s.refocus()
		return nil
	case closeAction:
		return popScreen()
	default:
		s.syncToDraft()
		s.moveToNextRow()
		return nil
	}
}

func (s *tierScreen) footerHint() string {
	if s.cursor < len(s.fields) {
		switch s.fields[s.cursor].name {
		case "provider":
			return providerRowFooterHint
		case "template":
			return templateRowFooterHint
		case saveChangesAction:
			return saveRowFooterHint
		case clearAction:
			return clearRowFooterHint
		case closeAction:
			return closeRowFooterHint
		}
	}
	return tierScreenFooterHint
}

func (s *tierScreen) View() string {
	backHint := tierScreenBackHint
	if s.dirty() {
		backHint = tierScreenDirtyBackHint
	}
	return renderForm(s.width, s.height, tierScreenTitle(s.tier), s.fields, s.cursor, "", backHint, s.footerHint())
}
