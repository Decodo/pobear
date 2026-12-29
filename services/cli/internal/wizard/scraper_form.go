package wizard

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/Decodo/pobear/pkg/provider"
)

type formState struct {
	url        string
	queryInput bool
	fetchConfig
	extractConfig
	concurrency string
	retries     string
}

func newFormState() formState {
	return formState{
		fetchConfig:   newFetchConfig(),
		extractConfig: newExtractConfig(),
		concurrency:   "8",
		retries:       "3",
	}
}

func computeFields(s formState) []field {
	label := "URL"
	if s.queryInput {
		label = "Query"
	}
	fields := []field{textAreaField("url", label, "(one per line)", s.url, textAreaWidth)}
	fields = append(fields, fetchTierRows(s.fetchConfig, s.queryInput)...)
	fields = append(fields, extractFields(s.extractConfig)...)

	fields = append(fields,
		numberField("concurrency", "Concurrency", "", s.concurrency, 1, nil),
		numberField("retries", "Retries", "", s.retries, 0, nil),
		field{name: saveActionName, label: "[ Save as " + savedJobFilename + " ]", kind: fieldChoice, options: []string{""}},
		field{name: runActionName, label: "[ Run ]", kind: fieldChoice, options: []string{""}},
	)

	return fields
}

type scrapeForm struct {
	state             formState
	fields            []field
	cursor            int
	width, height     int
	providerManifests []*provider.Manifest
	status            string

	session session
}

func newScrapeForm(providerManifests []*provider.Manifest, s session) *scrapeForm {
	f := &scrapeForm{
		state:             newFormState(),
		providerManifests: providerManifests,
		session:           s,
	}
	f.state.browserNames = s.browsers
	f.rebuild()
	return f
}

func (f *scrapeForm) rebuild() {
	focusedName := ""
	if len(f.fields) > 0 && f.cursor < len(f.fields) {
		focusedName = f.fields[f.cursor].name
	}

	f.state.queryInput = templateTakesQuery(f.providerManifests, f.state.fetchConfig)
	f.fields = computeFields(f.state)

	newCursor := 0
	for i, fld := range f.fields {
		if fld.name == focusedName {
			newCursor = i
			break
		}
	}
	f.cursor = newCursor
	f.refocus()
}

func (f *scrapeForm) refocus() {
	for i := range f.fields {
		if i == f.cursor {
			f.fields[i] = f.fields[i].focus()
		} else {
			f.fields[i] = f.fields[i].blur()
		}
	}
}

func (f *scrapeForm) providerOrTemplateChanged() bool {
	return syncProviderOrTemplateChanged(f.fields, &f.state.fetchConfig)
}

func (f *scrapeForm) syncStateFromFields() {
	skipOptions := f.providerOrTemplateChanged()

	for _, fld := range f.fields {
		switch {
		case fld.name == "url":
			f.state.url = fld.value()
		case fld.name == "profile":
			f.state.profile = fld.value()
		case fld.name == "proxyURL":
			f.state.proxyURL = fld.value()
		case fld.name == browserFieldName:
			f.state.browser = browserValue(fld)
		case fld.name == ladderFieldName:
			f.state.ladder = fld.value()
		case strings.HasPrefix(fld.name, "opt."):
			if skipOptions {
				continue
			}
			if f.state.providerOptions == nil {
				f.state.providerOptions = map[string]string{}
			}
			f.state.providerOptions[strings.TrimPrefix(fld.name, "opt.")] = fld.value()
		case fld.name == "extract":
			f.state.extract = fld.value()
		case fld.name == includeTagsName:
			f.state.includeTags = fld.value()
		case fld.name == excludeTagsName:
			f.state.excludeTags = fld.value()
		case fld.name == "concurrency":
			f.state.concurrency = fld.value()
		case fld.name == "retries":
			f.state.retries = fld.value()
		case strings.HasPrefix(fld.name, "css.name."):
			if i, ok := cssFieldIndex(fld.name, "css.name."); ok && i < len(f.state.cssFields) {
				f.state.cssFields[i].name = fld.value()
			}
		case strings.HasPrefix(fld.name, "css.selector."):
			if i, ok := cssFieldIndex(fld.name, "css.selector."); ok && i < len(f.state.cssFields) {
				f.state.cssFields[i].selector = fld.value()
			}
		}
	}
}

func (f *scrapeForm) Init() tea.Cmd {
	return nil
}

func (f *scrapeForm) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		f.width = msg.Width
		f.height = msg.Height
		return f, nil

	case tea.KeyMsg:
		switch msg.String() {
		case "esc":
			return f, popScreen()
		case "up", "down":
			if f.cursor < len(f.fields) && f.fields[f.cursor].capturesVerticalNav(msg.String()) {
				current := f.fields[f.cursor]
				updated, changed := current.update(msg)
				f.fields[f.cursor] = updated
				if changed && current.isStructural() {
					f.syncStateFromFields()
					f.rebuild()
				}
				return f, nil
			}
			f.syncStateFromFields()
			if msg.String() == "up" {
				f.cursor = (f.cursor - 1 + len(f.fields)) % len(f.fields)
			} else {
				f.cursor = (f.cursor + 1) % len(f.fields)
			}
			f.refocus()
			return f, nil
		case "tab":
			f.syncStateFromFields()
			f.cursor = (f.cursor + 1) % len(f.fields)
			f.refocus()
			return f, nil
		case "ctrl+d":
			if f.cursor < len(f.fields) {
				if i, ok := cssPairIndexFromFieldName(f.fields[f.cursor].name); ok {
					f.syncStateFromFields()
					f.state.cssFields = append(f.state.cssFields[:i], f.state.cssFields[i+1:]...)
					f.rebuild()
				}
			}
			return f, nil
		}

		if f.cursor < len(f.fields) && msg.String() == "enter" {
			switch f.fields[f.cursor].name {
			case "localTier":
				f.syncStateFromFields()
				return f, pushScreen(newTierScreen("local", &f.state.fetchConfig, f.providerManifests, f.rebuild))
			case "proxyTier":
				f.syncStateFromFields()
				return f, pushScreen(newTierScreen("proxy", &f.state.fetchConfig, f.providerManifests, f.rebuild))
			case "providerTier":
				f.syncStateFromFields()
				return f, pushScreen(newTierScreen("provider", &f.state.fetchConfig, f.providerManifests, f.rebuild))
			case addFieldName:
				f.syncStateFromFields()
				f.state.cssFields = append(f.state.cssFields, cssFieldPair{})
				f.rebuild()
				return f, nil
			case saveActionName:
				f.syncStateFromFields()
				f.status = doSave(f.state, f.session.paths.Providers)
				return f, nil
			case runActionName:
				f.syncStateFromFields()
				total := len(urlList(f.state))
				if total == 0 {
					f.status = "✗ no URLs to scrape"
					return f, nil
				}
				fetch := f.state.fetchConfig
				if f.state.queryInput {
					fetch.ladder = ""
				} else {
					if err := checkTiers(f.state.fetchConfig); err != nil {
						f.status = formError(err)
						return f, nil
					}
				}
				if msg := checkProviderCredential(fetch, f.session.paths.Providers, f.session.paths.Credentials); msg != "" {
					f.status = msg
					return f, nil
				}
				progress := newRunProgress(total)
				runCmd := startRun(f.session, f.state, progress)
				return f, tea.Batch(pushScreen(newRunningScreen(f, progress)), runCmd)
			}
		}

		if f.cursor < len(f.fields) {
			current := f.fields[f.cursor]
			updated, changed := current.update(msg)
			f.fields[f.cursor] = updated
			if changed && current.isStructural() {
				f.syncStateFromFields()
				f.rebuild()
			}
		}
		return f, nil
	}
	return f, nil
}

func (f *scrapeForm) setStatus(s string) {
	f.status = s
}

func (f *scrapeForm) View() string {
	return renderForm(f.width, f.height, "Scrape", f.fields, f.cursor, f.status, formBackHint, formFooterHint)
}
