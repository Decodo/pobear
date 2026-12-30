package wizard

import (
	"strconv"
	"strings"

	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

type fieldKind int

const (
	fieldText fieldKind = iota
	fieldChoice
	fieldNumber
	fieldTextArea
)

var bareEasterEgg bool

type field struct {
	name  string
	label string
	hint  string
	kind  fieldKind

	input     textinput.Model
	numberMin int
	numberMax *int

	textarea           textarea.Model
	textareaMaxVisible int

	options         []string
	choice          int
	filter          string
	displayOverride string
	wide            bool
}

func textField(name, label, hint, value string) field {
	ti := textinput.New()
	ti.Prompt = ""
	ti.SetValue(value)
	return field{name: name, label: label, hint: hint, kind: fieldText, input: ti}
}

func wideTextField(name, label, hint, value string) field {
	f := textField(name, label, hint, value)
	f.input.Width = textAreaWidth - 1
	f.wide = true
	f.input.CursorEnd()
	return f
}

func textAreaField(name, label, hint, value string, width int) field {
	ta := textarea.New()
	ta.Prompt = ""
	ta.ShowLineNumbers = false
	ta.CharLimit = 0
	ta.MaxHeight = 0
	ta.Placeholder = hint
	ta.SetWidth(width)
	ta.SetValue(value)
	f := field{name: name, label: label, kind: fieldTextArea, textarea: ta, textareaMaxVisible: textAreaHeight}
	f.resizeTextArea()
	return f
}

func (f *field) resizeTextArea() {
	h := f.textarea.LineCount()
	if h < 1 {
		h = 1
	}
	if h > f.textareaMaxVisible {
		h = f.textareaMaxVisible
	}
	f.textarea.SetHeight(h)
}

func numberField(name, label, hint, value string, min int, max *int) field {
	ti := textinput.New()
	ti.Prompt = ""
	ti.SetValue(value)
	return field{name: name, label: label, hint: hint, kind: fieldNumber, input: ti, numberMin: min, numberMax: max}
}

func choiceField(name, label, hint string, options []string, current string) field {
	idx := 0
	for i, o := range options {
		if o == current {
			idx = i
			break
		}
	}
	return field{name: name, label: label, hint: hint, kind: fieldChoice, options: options, choice: idx}
}

func providerPickerRow(current string, available bool) field {
	f := field{name: "provider", label: "Provider", hint: "(enter to choose)", kind: fieldChoice, options: []string{current}}
	switch {
	case !available:
		f.hint = ""
		f.displayOverride = "(none configured)"
	case current == "":
		f.displayOverride = "— not set"
	}
	return f
}

func templatePickerRow(current string) field {
	return field{name: "template", label: "Template", hint: "(enter to choose)", kind: fieldChoice, options: []string{current}}
}

func (f field) value() string {
	switch f.kind {
	case fieldChoice:
		return f.options[f.choice]
	case fieldTextArea:
		return f.textarea.Value()
	default:
		return f.input.Value()
	}
}

func (f field) focus() field {
	switch f.kind {
	case fieldChoice:
		f.filter = ""
	case fieldTextArea:
		f.textarea.Focus()
	default:
		f.input.Focus()
	}
	return f
}

func (f field) blur() field {
	switch f.kind {
	case fieldChoice:
	case fieldTextArea:
		f.textarea.Blur()
	default:
		f.input.Blur()
	}
	return f
}

func (f field) isStructural() bool {
	return f.kind == fieldChoice
}

func (f field) capturesVerticalNav(dir string) bool {
	if f.kind != fieldTextArea {
		return false
	}
	if dir == "up" {
		return f.textarea.Line() > 0
	}
	return f.textarea.Line() < f.textarea.LineCount()-1
}

func (f field) update(msg tea.Msg) (field, bool) {
	key, isKey := msg.(tea.KeyMsg)

	switch f.kind {
	case fieldChoice:
		if isKey {
			switch key.Type {
			case tea.KeyEnter, tea.KeyRight:
				f.choice = (f.choice + 1) % len(f.options)
				f.filter = ""
				return f, true
			case tea.KeyLeft:
				f.choice = (f.choice - 1 + len(f.options)) % len(f.options)
				f.filter = ""
				return f, true
			case tea.KeyRunes:
				return f.applyFilter(key.Runes)
			}
		}
		return f, false

	case fieldNumber:
		if isKey {
			switch key.String() {
			case "right":
				f.bumpNumber(1)
				return f, true
			case "left":
				f.bumpNumber(-1)
				return f, true
			}
		}
		var cmd tea.Cmd
		f.input, cmd = f.input.Update(msg)
		_ = cmd
		return f, true

	case fieldTextArea:
		f.textarea.SetHeight(f.textareaMaxVisible)
		var cmd tea.Cmd
		f.textarea, cmd = f.textarea.Update(msg)
		_ = cmd
		f.resizeTextArea()
		return f, true

	default:
		var cmd tea.Cmd
		f.input, cmd = f.input.Update(msg)
		_ = cmd
		return f, true
	}
}

func (f field) applyFilter(runes []rune) (field, bool) {
	before := f.choice
	for _, r := range runes {
		f.filter += string(r)
		if idx, ok := firstMatchIndex(f.options, f.filter); ok {
			f.choice = idx
			continue
		}
		f.filter = string(r)
		if idx, ok := firstMatchIndex(f.options, f.filter); ok {
			f.choice = idx
		}
	}
	return f, f.choice != before
}

func firstMatchIndex(options []string, filter string) (int, bool) {
	lower := strings.ToLower(filter)
	for i, o := range options {
		if strings.HasPrefix(strings.ToLower(o), lower) {
			return i, true
		}
	}
	return 0, false
}

func (f *field) bumpNumber(delta int) {
	n, err := strconv.Atoi(f.input.Value())
	if err != nil {
		n = f.numberMin
	}
	n += delta
	if n < f.numberMin {
		n = f.numberMin
	}
	if f.numberMax != nil && n > *f.numberMax {
		n = *f.numberMax
	}
	f.input.SetValue(strconv.Itoa(n))
	f.input.CursorEnd()
}

func (f field) render(cursor bool, valueWidth int) string {
	switch f.kind {
	case fieldTextArea:
		return f.renderTextArea(cursor, valueWidth)
	}

	marker := " "
	if cursor {
		marker = "›"
	}
	value := f.value()
	if f.wide {
		if value == "" {
			f.input.Width = 0
		} else {
			f.hint = ""
			value = truncatePlain(value, textAreaWidth)
		}
	}
	if f.displayOverride != "" {
		value = f.displayOverride
	}
	if f.kind != fieldChoice && cursor {
		value = f.input.View()
	}
	value = padRightPlain(value, valueWidth)
	label := padRightPlain(f.label, formLabelWidth)

	line := marker + " " + label + " " + value
	if f.hint != "" {
		line += " " + f.hint
	}
	return line
}

func (f field) renderTextArea(cursor bool, valueWidth int) string {
	marker := " "
	if cursor {
		marker = "›"
	}
	label := padRightPlain(f.label, formLabelWidth)
	indent := strings.Repeat(" ", lipgloss.Width(marker+" "+label+" "))

	valueLines := strings.Split(f.textarea.View(), "\n")
	rows := make([]string, len(valueLines))
	for i, vl := range valueLines {
		vl = padRightPlain(vl, valueWidth)
		if i == 0 {
			rows[i] = marker + " " + label + " " + vl
		} else {
			rows[i] = indent + vl
		}
	}
	return strings.Join(rows, "\n")
}
