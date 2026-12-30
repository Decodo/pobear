package wizard

import (
	"errors"
	"fmt"
	"maps"
	"strconv"
	"strings"

	"github.com/Decodo/pobear/pkg/provider"
	"github.com/Decodo/pobear/services/cli/internal/providerator"
)

type cssFieldPair struct {
	name, selector string
}

type fetchConfig struct {
	localConfigured bool
	profile         string
	proxyURL        string
	providerName    string
	templateName    string
	providerOptions map[string]string
	browser         string
	browserNames    []string
	ladder          string
}

func newFetchConfig() fetchConfig {
	return fetchConfig{profile: "chrome"}
}

func (c fetchConfig) equal(o fetchConfig) bool {
	return c.localConfigured == o.localConfigured && c.profile == o.profile && c.proxyURL == o.proxyURL &&
		c.providerName == o.providerName && c.templateName == o.templateName && c.browser == o.browser && c.ladder == o.ladder &&
		maps.Equal(c.providerOptions, o.providerOptions)
}

type extractConfig struct {
	extract     string
	cssFields   []cssFieldPair
	includeTags string
	excludeTags string
}

func newExtractConfig() extractConfig {
	return extractConfig{extract: "bare"}
}

const (
	includeTagsName = "includeTags"
	excludeTagsName = "excludeTags"
	tagsHint        = "(CSS selectors, one per line)"
)

const (
	addFieldName   = "addField"
	saveActionName = "saveAction"
	runActionName  = "runAction"
)

func cssFieldName(i int, part string) string {
	return "css." + part + "." + strconv.Itoa(i)
}

const localOff = "off"

func localTierFields(c fetchConfig) []field {
	current, hint := c.profile, "(TLS fingerprint + headers)"
	if !c.localConfigured {
		current, hint = localOff, "(don't fetch directly)"
	}
	return []field{choiceField("profile", "Profile", hint, []string{localOff, "chrome", "firefox", "safari"}, current)}
}

func proxyTierFields(c fetchConfig) []field {
	return []field{
		textField("proxyURL", "Proxy URL", "", c.proxyURL),
		choiceField("profile", "Profile", "(TLS fingerprint + headers)", []string{"chrome", "firefox", "safari"}, c.profile),
	}
}

func providerTierFields(c fetchConfig, manifests []*provider.Manifest) []field {
	return providerAndOptionFields(c, manifests)
}

func tierRowField(name, label string, configured bool, summary string) field {
	value := "— not set"
	if configured {
		value = "✓ " + summary
	}
	return field{name: name, label: label, hint: "(enter to configure)", kind: fieldChoice, options: []string{value}, choice: 0}
}

func (c fetchConfig) tierConfigured(tier string) bool {
	switch tier {
	case "local":
		return c.localConfigured
	case "proxy":
		return c.proxyURL != ""
	case "provider":
		return c.providerName != ""
	}
	return false
}

func (c *fetchConfig) clearTier(tier string) {
	switch tier {
	case "local":
		c.localConfigured = false
	case "proxy":
		c.proxyURL = ""
	case "provider":
		c.providerName, c.templateName, c.providerOptions = "", "", nil
	}
}

func fetchTierRows(c fetchConfig, queryInput bool) []field {
	providerSummary := c.providerName
	if providerSummary != "" && c.templateName != "" {
		providerSummary += " / " + c.templateName
	}
	providerRow := tierRowField("providerTier", "Provider", c.tierConfigured("provider"), providerSummary)
	if queryInput {
		return []field{providerRow}
	}
	return []field{
		tierRowField("localTier", "Local", c.tierConfigured("local"), c.profile),
		tierRowField("proxyTier", "Proxy", c.tierConfigured("proxy"), c.proxyURL),
		providerRow,
		browserField(c),
		wideTextField(ladderFieldName, "Ladder", "(your own steps, e.g. local,local+chrome,provider)", c.ladder),
	}
}

const (
	browserFieldName = "browser"
	ladderFieldName  = "ladder"
)

func browserField(c fetchConfig) field {
	current, hint := c.browser, "(runs the page's JavaScript; Profile isn't used)"
	if current == "" {
		current, hint = localOff, "(←/→ to load pages in an installed browser)"
	}
	return choiceField(browserFieldName, "Browser", hint, append([]string{localOff}, c.browserNames...), current)
}

func browserValue(f field) string {
	if v := f.value(); v != localOff {
		return v
	}
	return ""
}

func checkTiers(c fetchConfig) error {
	if strings.TrimSpace(c.ladder) != "" {
		return checkLadder(c)
	}
	switch {
	case c.browser != "" && c.tierConfigured("provider"):
		return errors.New("Browser can't be combined with Provider: use Ladder, e.g. local+chrome,provider") //nolint:staticcheck // starts with the form's own label
	case c.browser != "" && len(ladderTiers(c)) > 1:
		return errors.New("Browser works with Local or Proxy, not both: use Ladder, e.g. local,proxy+chrome") //nolint:staticcheck // starts with the form's own label
	case c.browser == "" && len(ladderTiers(c)) == 0:
		return errors.New("configure at least one of Local/Proxy/Provider")
	}
	return nil
}

func ladderTiers(c fetchConfig) []string {
	var tiers []string
	for _, tier := range []string{"local", "proxy", "provider"} {
		if c.tierConfigured(tier) {
			tiers = append(tiers, tier)
		}
	}
	return tiers
}

func urlInputManifests(manifests []*provider.Manifest) []*provider.Manifest {
	out := make([]*provider.Manifest, 0, len(manifests))
	for _, m := range manifests {
		if len(m.Templates) == 0 {
			if m.Input != provider.InputQuery {
				out = append(out, m)
			}
			continue
		}
		var kept []provider.Template
		for _, t := range m.Templates {
			if t.Input != provider.InputQuery {
				kept = append(kept, t)
			}
		}
		switch len(kept) {
		case 0:
		case len(m.Templates):
			out = append(out, m)
		default:
			filtered := *m
			filtered.Templates = kept
			out = append(out, &filtered)
		}
	}
	return out
}

func templateTakesQuery(manifests []*provider.Manifest, c fetchConfig) bool {
	if c.providerName == "" {
		return false
	}
	m, ok := providerator.Lookup(manifests, c.providerName)
	if !ok {
		return false
	}
	rt, err := provider.ResolveTemplate(m, effectiveTemplateName(m, c.templateName))
	return err == nil && rt.Input == provider.InputQuery
}

func resolveFetchUseAndLadder(c fetchConfig) (use string, ladder bool) {
	tiers := ladderTiers(c)
	if len(tiers) == 0 {
		if c.browser != "" {
			return "local", false
		}
		return "", false
	}
	return tiers[0], len(tiers) > 1
}

func extractFields(c extractConfig) []field {
	extractField := choiceField("extract", "Extract", extractHint(c.extract), []string{"bare", "raw", "markdown", "markdown-only-main", "css fields"}, c.extract)
	if bareEasterEgg && c.extract == "bare" {
		extractField.displayOverride = "bear"
	}
	fields := []field{extractField}

	if c.extract == "css fields" {
		for i, pair := range c.cssFields {
			fields = append(fields,
				textField(cssFieldName(i, "name"), "  Field name", "(ctrl+d remove)", pair.name),
				textField(cssFieldName(i, "selector"), "    Selector", "", pair.selector),
			)
		}
		fields = append(fields, field{name: addFieldName, label: "  + add field", kind: fieldChoice, options: []string{""}})
	}
	if takesTagFilters(c.extract) {
		fields = append(fields,
			textAreaField(includeTagsName, "  Include tags", tagsHint, c.includeTags, textAreaWidth),
			textAreaField(excludeTagsName, "  Exclude tags", tagsHint, c.excludeTags, textAreaWidth),
		)
	}
	return fields
}

func takesTagFilters(extract string) bool {
	return extract == "markdown" || extract == "markdown-only-main"
}

func extractHint(choice string) string {
	switch choice {
	case "bare":
		return "(the fetched body, no envelope)"
	case "raw":
		return "(the fetched body in data.raw)"
	case "markdown":
		return "(the whole page as Markdown)"
	case "markdown-only-main":
		return "(main content only, no nav/footer/banners)"
	case "css fields":
		return "(name=selector pairs below)"
	default:
		return ""
	}
}

func manifestNames(manifests []*provider.Manifest) []string {
	names := make([]string, len(manifests))
	for i, m := range manifests {
		names[i] = m.Name
	}
	return names
}

func providerAndOptionFields(c fetchConfig, manifests []*provider.Manifest) []field {
	fields := []field{providerPickerRow(c.providerName, len(manifests) > 0)}

	m, ok := providerator.Lookup(manifests, c.providerName)
	if !ok {
		return fields
	}
	return append(fields, providerFields(c, m)...)
}

func defaultTemplateName(m *provider.Manifest) string {
	for _, t := range m.Templates {
		if t.Default {
			return t.Name
		}
	}
	if len(m.Templates) == 0 {
		return ""
	}
	return m.Templates[0].Name
}

func effectiveTemplateName(m *provider.Manifest, current string) string {
	if len(m.Templates) < 2 || current != "" {
		return current
	}
	return defaultTemplateName(m)
}

func providerFields(c fetchConfig, m *provider.Manifest) []field {
	switch len(m.Templates) {
	case 0:
		return optionFields(m.Options, m.Name, c)
	case 1:
		opts, _ := providerator.ResolveTemplate(m, "")
		return optionFields(opts, m.Name, c)
	}

	selected := effectiveTemplateName(m, c.templateName)
	fields := []field{templatePickerRow(selected)}
	if opts, err := providerator.ResolveTemplate(m, selected); err == nil {
		fields = append(fields, optionFields(opts, selected, c)...)
	}
	return fields
}

func optionFields(opts []provider.Option, hintSource string, c fetchConfig) []field {
	hint := "(" + hintSource + " option)"
	fields := make([]field, len(opts))
	for i, opt := range opts {
		fields[i] = optionField(opt, hint, optionValue(c, opt))
	}
	return fields
}

func optionFieldName(name string) string {
	return "opt." + name
}

func optionLabel(name string) string {
	label := strings.ReplaceAll(name, "_", " ")
	if label == "" {
		return label
	}
	return strings.ToUpper(label[:1]) + label[1:]
}

func optionValue(c fetchConfig, opt provider.Option) string {
	if v, ok := c.providerOptions[opt.Name]; ok {
		return v
	}
	if opt.Default != nil {
		return fmt.Sprint(opt.Default)
	}
	return ""
}

func optionField(opt provider.Option, hint, current string) field {
	name, label := optionFieldName(opt.Name), optionLabel(opt.Name)
	switch opt.Type {
	case "enum":
		return choiceField(name, label, hint, opt.Values, current)
	case "bool":
		return choiceField(name, label, hint, []string{"false", "true"}, current)
	case "int":
		min := 0
		if opt.Min != nil {
			min = *opt.Min
		}
		return numberField(name, label, hint, current, min, opt.Max)
	default:
		return textField(name, label, hint, current)
	}
}

func syncProviderOrTemplateChanged(fields []field, fc *fetchConfig) bool {
	for _, fld := range fields {
		if fld.name != "provider" {
			continue
		}
		if v := fld.value(); v != fc.providerName {
			fc.providerName = v
			fc.templateName = ""
			fc.providerOptions = nil
			return true
		}
		break
	}

	for _, fld := range fields {
		if fld.name != "template" {
			continue
		}
		if v := fld.value(); v != fc.templateName {
			fc.templateName = v
			fc.providerOptions = nil
			return true
		}
		break
	}
	return false
}

func cssFieldIndex(name, prefix string) (int, bool) {
	i, err := strconv.Atoi(strings.TrimPrefix(name, prefix))
	return i, err == nil
}

func cssPairIndexFromFieldName(name string) (int, bool) {
	if i, ok := cssFieldIndex(name, "css.name."); ok {
		return i, true
	}
	return cssFieldIndex(name, "css.selector.")
}
