package wizard

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/Decodo/pobear/pkg/provider"
)

const (
	listPickerBackHint     = "enter: pick   esc: cancel"
	listPickerFooterHint   = "↑/↓ move   type to filter   enter pick   esc cancel"
	listPickerFilterLabel  = "Filter  "
	listPickerNameWidth    = 24
	listPickerHintWidth    = len("(query)")
	listPickerOverheadRows = 7
	listPickerMinVisible   = 3
	listPickerWidthMargin  = 4
	listPickerMinWidth     = 2 + listPickerNameWidth + 1 + listPickerHintWidth + listPickerWidthMargin
	listPickerMinHeight    = listPickerOverheadRows + listPickerMinVisible
)

type pickerItem struct {
	name string
	hint string
}

type pickerNoun struct {
	one, many string
}

func (n pickerNoun) count(c int) string {
	if c == 1 {
		return n.one
	}
	return n.many
}

var (
	templatesNoun = pickerNoun{one: "template", many: "templates"}
	providersNoun = pickerNoun{one: "provider", many: "providers"}
)

func templateItems(templates []provider.Template) []pickerItem {
	items := make([]pickerItem, len(templates))
	for i, t := range templates {
		items[i] = pickerItem{name: t.Name}
		if t.Input == provider.InputQuery {
			items[i].hint = "(query)"
		}
	}
	return items
}

func filterItems(items []pickerItem, filter string) []pickerItem {
	needle := strings.ToLower(filter)
	var out []pickerItem
	for _, it := range items {
		if strings.Contains(strings.ToLower(it.name), needle) {
			out = append(out, it)
		}
	}
	return out
}

type listPicker struct {
	title   string
	noun    pickerNoun
	items   []pickerItem
	filter  textinput.Model
	matches []pickerItem
	onPick  func(name string)

	cursor, offset int
	width, height  int
}

func newListPicker(title string, noun pickerNoun, items []pickerItem, current, filter string, onPick func(string)) *listPicker {
	ti := textinput.New()
	ti.Prompt = ""
	ti.Placeholder = "type to filter"
	ti.SetValue(filter)
	ti.Focus()

	p := &listPicker{title: title, noun: noun, items: items, filter: ti, onPick: onPick}
	p.matches = filterItems(items, filter)
	for i, it := range p.matches {
		if it.name == current {
			p.cursor = i
			break
		}
	}
	return p
}

func (p *listPicker) visibleRows() int {
	return min(len(p.items), max(p.height-listPickerOverheadRows, listPickerMinVisible))
}

func (p *listPicker) countLine(start, end int) string {
	total := len(p.items)
	count := fmt.Sprintf("%d %s", total, p.noun.count(total))
	if p.filter.Value() != "" {
		count = fmt.Sprintf("%d of %d %s", len(p.matches), total, p.noun.count(total))
	}
	if len(p.matches) > end-start {
		return fmt.Sprintf("%d-%d shown · %s", start+1, end, count)
	}
	return count
}

func (p *listPicker) clampScroll() {
	if len(p.matches) == 0 {
		p.cursor, p.offset = 0, 0
		return
	}
	p.cursor = max(0, min(p.cursor, len(p.matches)-1))

	visible := p.visibleRows()
	if p.cursor < p.offset {
		p.offset = p.cursor
	}
	if p.cursor >= p.offset+visible {
		p.offset = p.cursor - visible + 1
	}
	p.offset = max(0, min(p.offset, maxScrollOffset(len(p.matches), visible)))
}

func (p *listPicker) Init() tea.Cmd { return nil }

func (p *listPicker) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		p.width, p.height = msg.Width, msg.Height
		p.resizeFilter()
		p.clampScroll()
		return p, nil

	case tea.KeyMsg:
		switch msg.String() {
		case "esc":
			return p, popScreen()
		case "enter":
			if len(p.matches) == 0 {
				return p, nil
			}
			p.onPick(p.matches[p.cursor].name)
			return p, popScreen()
		case "up":
			if p.cursor > 0 {
				p.cursor--
			}
			p.clampScroll()
			return p, nil
		case "down":
			if p.cursor < len(p.matches)-1 {
				p.cursor++
			}
			p.clampScroll()
			return p, nil
		}

		before := p.filter.Value()
		var cmd tea.Cmd
		p.filter, cmd = p.filter.Update(msg)
		if p.filter.Value() != before {
			p.matches = filterItems(p.items, p.filter.Value())
			p.cursor, p.offset = 0, 0
			p.clampScroll()
		}
		return p, cmd
	}
	return p, nil
}

func (p *listPicker) resizeFilter() {
	p.filter.Width = p.innerWidth() - len(listPickerFilterLabel) - 1
	pos := p.filter.Position()
	p.filter.CursorStart()
	p.filter.SetCursor(pos)
}

func (p *listPicker) innerWidth() int {
	return min(p.width-listPickerWidthMargin, formInnerWidth)
}

func formatPickerRow(it pickerItem, selected bool) string {
	marker := "  "
	if selected {
		marker = "› "
	}
	line := marker + padRightPlain(truncatePlain(it.name, listPickerNameWidth), listPickerNameWidth)
	if it.hint != "" {
		line += " " + it.hint
	}
	if selected {
		return selectedStyle.Render(line)
	}
	return line
}

func (p *listPicker) View() string {
	if p.width < listPickerMinWidth || p.height < listPickerMinHeight {
		return lipgloss.Place(p.width, p.height, lipgloss.Center, lipgloss.Center, fallbackMessage())
	}

	innerWidth := p.innerWidth()
	lines := []string{listPickerFilterLabel + p.filter.View(), ""}

	visible := p.visibleRows()
	end := min(p.offset+visible, len(p.matches))
	rows := make([]string, 0, visible)
	if len(p.matches) == 0 {
		rows = append(rows, truncatePlain(fmt.Sprintf("no %s match %q", p.noun.many, p.filter.Value()), innerWidth))
	}
	for i := p.offset; i < end; i++ {
		rows = append(rows, formatPickerRow(p.matches[i], i == p.cursor))
	}
	for len(rows) < visible {
		rows = append(rows, "")
	}
	lines = append(lines, rows...)
	lines = append(lines, "", p.countLine(p.offset, end))

	box := frameBox(innerWidth, p.title, listPickerBackHint, strings.Join(lines, "\n"), false)
	return placeWithBear(box, listPickerFooterHint, p.width, p.height, false)
}
