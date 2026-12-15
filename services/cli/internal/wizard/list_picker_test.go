package wizard

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/Decodo/pobear/pkg/provider"
)

func namesOf(items []pickerItem) []string {
	names := make([]string, len(items))
	for i, it := range items {
		names[i] = it.name
	}
	return names
}

func TestFilterItems(t *testing.T) {
	items := pickerItems("universal", "google_search", "amazon", "amazon_search", "Bing_Search")

	tests := []struct {
		name   string
		filter string
		want   []string
	}{
		{"empty filter keeps every template in manifest order", "", []string{"universal", "google_search", "amazon", "amazon_search", "Bing_Search"}},
		{"prefix", "amaz", []string{"amazon", "amazon_search"}},
		{"matches anywhere in the name", "search", []string{"google_search", "amazon_search", "Bing_Search"}},
		{"ignores case", "SEARCH", []string{"google_search", "amazon_search", "Bing_Search"}},
		{"no match", "walmart", []string{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := namesOf(filterItems(items, tt.filter))
			if !slices.Equal(got, tt.want) {
				t.Errorf("filterItems(%q) = %v, want %v", tt.filter, got, tt.want)
			}
		})
	}
}

func pickerItems(names ...string) []pickerItem {
	out := make([]pickerItem, len(names))
	for i, n := range names {
		out[i] = pickerItem{name: n}
	}
	return out
}

func newTestPicker(items []pickerItem, current, filter string, onPick func(string)) *listPicker {
	return newListPicker("Template", templatesNoun, items, current, filter, onPick)
}

func pressKey(m tea.Model, key tea.KeyType) tea.Cmd {
	_, cmd := m.Update(tea.KeyMsg{Type: key})
	return cmd
}

func highlighted(p *listPicker) string {
	if len(p.matches) == 0 {
		return ""
	}
	return p.matches[p.cursor].name
}

func TestListPickerStartsOnTheCurrentTemplate(t *testing.T) {
	p := newTestPicker(pickerItems("universal", "google", "amazon"), "google", "", nil)

	if got := highlighted(p); got != "google" {
		t.Errorf("highlighted = %q, want google", got)
	}
}

func TestListPickerStartsOnTheFirstMatchWhenCurrentIsFilteredOut(t *testing.T) {
	p := newTestPicker(pickerItems("universal", "amazon", "amazon_search"), "universal", "am", nil)

	if got := highlighted(p); got != "amazon" {
		t.Errorf("highlighted = %q, want amazon", got)
	}
}

func TestListPickerTypingNarrowsAndResetsTheCursor(t *testing.T) {
	p := newTestPicker(pickerItems("universal", "google_search", "amazon", "amazon_search"), "amazon_search", "", nil)

	pressRunes(p, "search")

	if got := namesOf(p.matches); !slices.Equal(got, []string{"google_search", "amazon_search"}) {
		t.Errorf("matches = %v, want [google_search amazon_search]", got)
	}
	if got := highlighted(p); got != "google_search" {
		t.Errorf("highlighted = %q, want google_search (the first match)", got)
	}

	pressKey(p, tea.KeyBackspace)
	if got := len(p.matches); got != 2 {
		t.Errorf("after backspace: %d matches, want 2 (\"searc\")", got)
	}
}

func TestListPickerArrowsStopAtBothEnds(t *testing.T) {
	p := newTestPicker(pickerItems("a", "b", "c"), "a", "", nil)

	pressKey(p, tea.KeyUp)
	if got := highlighted(p); got != "a" {
		t.Errorf("up at the top: highlighted = %q, want a", got)
	}
	for range 5 {
		pressKey(p, tea.KeyDown)
	}
	if got := highlighted(p); got != "c" {
		t.Errorf("down past the end: highlighted = %q, want c", got)
	}
}

func TestListPickerEnterPicksTheHighlightedTemplate(t *testing.T) {
	var picked []string
	p := newTestPicker(pickerItems("universal", "google", "amazon"), "universal", "", func(name string) {
		picked = append(picked, name)
	})

	pressKey(p, tea.KeyDown)
	cmd := pressKey(p, tea.KeyEnter)

	if !slices.Equal(picked, []string{"google"}) {
		t.Errorf("onPick calls = %v, want [google]", picked)
	}
	if cmd == nil {
		t.Fatal("enter returned no command, want popScreen")
	}
	if _, ok := cmd().(popScreenMsg); !ok {
		t.Errorf("enter produced %T, want popScreenMsg", cmd())
	}
}

func TestListPickerEnterWithNoMatchesDoesNothing(t *testing.T) {
	called := false
	p := newTestPicker(pickerItems("universal"), "universal", "", func(string) { called = true })

	pressRunes(p, "zzz")
	cmd := pressKey(p, tea.KeyEnter)

	if called {
		t.Error("onPick was called with no matches")
	}
	if cmd != nil {
		t.Errorf("enter with no matches returned %T, want nil", cmd())
	}
}

func TestListPickerEscClosesWithoutPicking(t *testing.T) {
	called := false
	p := newTestPicker(pickerItems("universal", "google"), "universal", "", func(string) { called = true })

	pressKey(p, tea.KeyDown)
	cmd := pressKey(p, tea.KeyEsc)

	if called {
		t.Error("onPick was called on esc")
	}
	if cmd == nil {
		t.Fatal("esc returned no command, want popScreen")
	}
	if _, ok := cmd().(popScreenMsg); !ok {
		t.Errorf("esc produced %T, want popScreenMsg", cmd())
	}
}

func TestListPickerScrollFollowsTheCursor(t *testing.T) {
	p := newTestPicker(pickerItems("t0", "t1", "t2", "t3", "t4", "t5", "t6", "t7", "t8", "t9"), "t0", "", nil)
	p.Update(tea.WindowSizeMsg{Width: 120, Height: listPickerOverheadRows + 4})

	visible := p.visibleRows()
	if visible != 4 {
		t.Fatalf("visibleRows = %d, want 4", visible)
	}
	for range 5 {
		pressKey(p, tea.KeyDown)
	}
	if p.cursor != 5 || p.offset != 2 {
		t.Errorf("after 5 downs: cursor %d offset %d, want 5 and 2 (cursor on the last visible row)", p.cursor, p.offset)
	}
	for range 5 {
		pressKey(p, tea.KeyUp)
	}
	if p.cursor != 0 || p.offset != 0 {
		t.Errorf("back at the top: cursor %d offset %d, want 0 and 0", p.cursor, p.offset)
	}
}

func TestListPickerStartsScrolledToTheCurrentTemplate(t *testing.T) {
	p := newTestPicker(pickerItems("t0", "t1", "t2", "t3", "t4", "t5", "t6", "t7", "t8", "t9"), "t8", "", nil)
	p.Update(tea.WindowSizeMsg{Width: 120, Height: listPickerOverheadRows + 4})

	if p.offset > p.cursor || p.cursor >= p.offset+p.visibleRows() {
		t.Errorf("cursor %d is outside the window [%d, %d)", p.cursor, p.offset, p.offset+p.visibleRows())
	}
}

func TestTemplateItemsMarkQueryTemplates(t *testing.T) {
	items := templateItems([]provider.Template{
		{Name: "universal"},
		{Name: "google_search", Input: provider.InputQuery},
		{Name: "amazon", Input: provider.InputURL},
	})

	want := []pickerItem{{name: "universal"}, {name: "google_search", hint: "(query)"}, {name: "amazon"}}
	if !slices.Equal(items, want) {
		t.Errorf("templateItems = %v, want %v", items, want)
	}
}

func TestListPickerCountLine(t *testing.T) {
	tests := []struct {
		name   string
		items  []pickerItem
		filter string
		height int
		want   string
	}{
		{"one item", pickerItems("decodo"), "", 20, "1 template"},
		{"several items", pickerItems("a", "b"), "", 20, "2 templates"},
		{"filtered", pickerItems("amazon", "bing", "amazon_search"), "amazon", 20, "2 of 3 templates"},
		{"filtered to one of one", pickerItems("decodo"), "dec", 20, "1 of 1 template"},
		{"scrolling", pickerItems("a", "b", "c", "d", "e"), "", listPickerOverheadRows + 3, "1-3 shown · 5 templates"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := newTestPicker(tt.items, "", tt.filter, nil)
			p.Update(tea.WindowSizeMsg{Width: 100, Height: tt.height})

			end := min(p.offset+p.visibleRows(), len(p.matches))
			if got := p.countLine(p.offset, end); got != tt.want {
				t.Errorf("countLine = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestListPickerLongFilterKeepsTheBoxHeight(t *testing.T) {
	names := make([]string, 34)
	for i := range names {
		names[i] = fmt.Sprintf("template_%02d", i)
	}
	tests := []struct {
		name string
		typ  func(p *listPicker, text string)
	}{
		{"typed", func(p *listPicker, text string) {
			for _, r := range text {
				p.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
			}
		}},
		{"pasted", func(p *listPicker, text string) {
			p.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(text), Paste: true})
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := newTestPicker(pickerItems(names...), "", "", nil)
			p.Update(tea.WindowSizeMsg{Width: 100, Height: 30})

			tt.typ(p, strings.Repeat("a", 116)+"wxyz")

			view := ansi.Strip(p.View())
			if got := strings.Count(view, "\n") + 1; got != 30 {
				t.Errorf("View() has %d lines, want 30 (the terminal height)", got)
			}
			if !strings.Contains(view, "Template ─") {
				t.Errorf("View() lost the title; first line %q", strings.SplitN(view, "\n", 2)[0])
			}
			if !strings.Contains(view, "awxyz") {
				t.Errorf("View() doesn't show the end of the filter, want it scrolled to the cursor:\n%s", view)
			}
		})
	}
}

func TestListPickerLongFilterSurvivesAResize(t *testing.T) {
	names := make([]string, 34)
	for i := range names {
		names[i] = fmt.Sprintf("template_%02d", i)
	}
	filter := strings.Repeat("a", 60) + "MIDDLE" + strings.Repeat("b", 50) + "wxyz"
	tests := []struct {
		name           string
		from, to       tea.WindowSizeMsg
		left           int
		wantNearCursor string
	}{
		{"narrower, cursor at the end", tea.WindowSizeMsg{Width: 100, Height: 30}, tea.WindowSizeMsg{Width: 70, Height: 20}, 0, "bwxyz"},
		{"narrower, cursor in the middle", tea.WindowSizeMsg{Width: 100, Height: 30}, tea.WindowSizeMsg{Width: 70, Height: 20}, 54, "MIDDLE"},
		{"wider", tea.WindowSizeMsg{Width: 70, Height: 20}, tea.WindowSizeMsg{Width: 100, Height: 30}, 0, "bwxyz"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := newTestPicker(pickerItems(names...), "", "", nil)
			p.Update(tt.from)
			p.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(filter), Paste: true})
			for range tt.left {
				p.Update(tea.KeyMsg{Type: tea.KeyLeft})
			}

			p.Update(tt.to)

			view := ansi.Strip(p.View())
			if got := strings.Count(view, "\n") + 1; got != tt.to.Height {
				t.Errorf("View() has %d lines after resizing to %dx%d, want %d", got, tt.to.Width, tt.to.Height, tt.to.Height)
			}
			if !strings.Contains(view, "Template ─") {
				t.Errorf("View() lost the title; first line %q", strings.SplitN(view, "\n", 2)[0])
			}
			if !strings.Contains(view, tt.wantNearCursor) {
				t.Errorf("View() doesn't show %q near the cursor:\n%s", tt.wantNearCursor, view)
			}
			if p.filter.Value() != filter {
				t.Errorf("filter = %q, want it unchanged by the resize", p.filter.Value())
			}
			if want := len(filter) - tt.left; p.filter.Position() != want {
				t.Errorf("cursor at %d after the resize, want it kept at %d", p.filter.Position(), want)
			}
		})
	}
}
