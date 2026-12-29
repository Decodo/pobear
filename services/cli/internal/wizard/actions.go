package wizard

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync/atomic"

	"github.com/Decodo/pobear/pkg/fault"
	"github.com/Decodo/pobear/pkg/jobresult"
	"github.com/Decodo/pobear/pkg/jobspec"
	"github.com/Decodo/pobear/services/cli/internal/providerator"
)

const savedJobFilename = "job.yaml"

func resolveProviderOptions(fc fetchConfig, providersDir string, urlTemplatesOnly bool) (templateName string, options map[string]any, err error) {
	manifests, err := providerator.New(providersDir).Load()
	if err != nil {
		return "", nil, err
	}
	if urlTemplatesOnly {
		manifests = urlInputManifests(manifests)
	}
	m, ok := providerator.Lookup(manifests, fc.providerName)
	if !ok {
		return "", nil, fmt.Errorf("unknown provider %q", fc.providerName)
	}

	templateName = effectiveTemplateName(m, fc.templateName)
	declared, err := providerator.ResolveTemplate(m, templateName)
	if err != nil {
		return "", nil, err
	}
	hasDefault := make(map[string]bool, len(declared))
	for _, o := range declared {
		hasDefault[o.Name] = o.Default != nil
	}
	set := make(map[string]string, len(fc.providerOptions))
	for name, value := range fc.providerOptions {
		if value != "" || hasDefault[name] {
			set[name] = value
		}
	}
	options, err = providerator.ValidateOptions(m.Name, declared, set)
	if err != nil {
		return "", nil, err
	}
	return templateName, options, nil
}

func checkProviderCredential(fc fetchConfig, providersDir, credentialsPath string) string {
	names := fc.providerNames()
	if len(names) == 0 {
		return ""
	}
	manifests, err := providerator.New(providersDir).Load()
	if err != nil {
		return "✗ " + err.Error()
	}
	for _, name := range names {
		m, ok := providerator.Lookup(manifests, name)
		if !ok {
			return fmt.Sprintf("✗ unknown provider %q", name)
		}
		hasCred, err := providerator.CheckCredential(m, credentialsPath)
		if err != nil {
			return "✗ " + err.Error()
		}
		if !hasCred {
			return fmt.Sprintf("✗ provider %q has no credential — run \"pobear auth %s\", or use \"Manage credentials\" from the main menu", m.Name, m.Name)
		}
	}
	return ""
}

func buildStages(c extractConfig) []jobspec.Stage {
	switch c.extract {
	case "raw":
		return []jobspec.Stage{{Use: c.extract}}
	case "markdown", "markdown-only-main":
		return []jobspec.Stage{{Use: c.extract, IncludeTags: nonBlankLines(c.includeTags), ExcludeTags: nonBlankLines(c.excludeTags)}}
	case "css fields":
		fields := map[string]string{}
		for _, pair := range c.cssFields {
			if pair.name == "" || pair.selector == "" {
				continue
			}
			fields[pair.name] = pair.selector
		}
		return []jobspec.Stage{{Use: "css", Fields: fields}}
	default:
		return nil
	}
}

func nonBlankLines(s string) []string {
	var lines []string
	for line := range strings.SplitSeq(s, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			lines = append(lines, line)
		}
	}
	return lines
}

var (
	tagFilterPath = regexp.MustCompile(`^stages\[\d+\]\.(include|exclude)Tags$`)
	cssFieldPath  = regexp.MustCompile(`^stages\[\d+\]\.fields\.(.+)$`)
)

func formError(err error) string {
	verr, ok := errors.AsType[*jobspec.ValidationError](err)
	if !ok {
		return "✗ " + err.Error()
	}
	if ladderPath.MatchString(verr.Field) {
		return "✗ " + strings.ReplaceAll(ladderLabels.Replace(ladderStepRef.ReplaceAllString(verr.Message, "Ladder")), "`", "")
	}
	var label string
	if m := tagFilterPath.FindStringSubmatch(verr.Field); m != nil {
		label = map[string]string{"include": "Include tags", "exclude": "Exclude tags"}[m[1]]
	} else if m := cssFieldPath.FindStringSubmatch(verr.Field); m != nil {
		label = fmt.Sprintf("CSS field %q", m[1])
	}
	rest, ok := strings.CutPrefix(verr.Message, "`"+verr.Field+"`")
	if label == "" || !ok {
		return "✗ " + err.Error()
	}
	return "✗ " + label + strings.ReplaceAll(rest, "`", "")
}

type resultRow struct {
	target string
	status string
	detail string
	raw    map[string]any
	bare   bool
	body   string
	kind   fault.Kind
}

type sinkItem struct {
	URL      string         `json:"url"`
	Query    string         `json:"query"`
	FinalURL string         `json:"finalUrl"`
	Status   int            `json:"status"`
	Body     *string        `json:"body"`
	Depth    int            `json:"depth"`
	Data     map[string]any `json:"data"`
	Tier     string         `json:"tier"`
	Step     string         `json:"step"`
	Attempts []any          `json:"attempts"`
}

func parseSinkItems(buf []byte) map[string]sinkItem {
	items := map[string]sinkItem{}
	dec := json.NewDecoder(bytes.NewReader(buf))
	for {
		var item sinkItem
		if err := dec.Decode(&item); err != nil {
			break
		}
		items[item.URL+item.Query] = item
	}
	return items
}

func summarizeData(data map[string]any) string {
	keys := make([]string, 0, len(data))
	for k := range data {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		v := strings.ReplaceAll(fmt.Sprintf("%v", data[k]), "\n", " ")
		const maxValueLen = 40
		if len(v) > maxValueLen {
			v = v[:maxValueLen] + "…"
		}
		parts = append(parts, k+": "+v)
	}
	return strings.Join(parts, "  ")
}

func bodyPreview(body string) string {
	preview := strings.TrimSpace(strings.ReplaceAll(body, "\n", " "))
	const maxLen = 80
	if len(preview) > maxLen {
		preview = preview[:maxLen] + "…"
	}
	return preview
}

func buildResultRows(items []jobresult.Item, sinkItems map[string]sinkItem, bare bool) []resultRow {
	rows := make([]resultRow, len(items))
	for i, item := range items {
		target, subjectKey := item.URL, "url"
		if item.Query != "" {
			target, subjectKey = item.Query, "query"
		}
		row := resultRow{target: target, bare: bare}
		raw := map[string]any{subjectKey: target}
		switch item.Outcome {
		case jobresult.Succeeded:
			row.status = "✓"
			raw["outcome"] = "succeeded"
			if si, ok := sinkItems[target]; ok {
				row.status = fmt.Sprintf("✓ %d", si.Status)
				row.detail = summarizeData(si.Data)
				if row.detail == "" && si.Body != nil {
					row.detail = bodyPreview(*si.Body)
				}
				if via := cmp.Or(si.Step, si.Tier); via != "" && row.detail != "" {
					row.detail = "(" + via + ") " + row.detail
				}
				if si.FinalURL != "" {
					raw["finalUrl"] = si.FinalURL
				}
				raw["status"] = si.Status
				raw["depth"] = si.Depth
				if si.Body != nil {
					row.body = *si.Body
					raw["body"] = *si.Body
				}
				raw["tier"] = si.Tier
				if si.Step != "" {
					raw["step"] = si.Step
					if len(si.Attempts) > 0 {
						raw["attempts"] = si.Attempts
					}
				}
				if len(si.Data) > 0 {
					raw["data"] = si.Data
				}
			}
		case jobresult.Failed:
			row.status = "✗"
			row.detail = strings.ReplaceAll(item.Err, "\n", " ")
			row.kind = item.Kind
			raw["outcome"] = "failed"
			raw["error"] = item.Err
			if item.Kind != "" {
				raw["kind"] = string(item.Kind)
			}
		case jobresult.Skipped:
			row.status = "skip"
			row.detail = strings.ReplaceAll(item.Err, "\n", " ")
			raw["outcome"] = "skipped"
			raw["reason"] = item.Err
		}
		row.raw = raw
		rows[i] = row
	}
	sort.SliceStable(rows, func(i, j int) bool {
		return rows[i].status != "skip" && rows[j].status == "skip"
	})
	return rows
}

type runProgress struct {
	completed atomic.Int64
	total     int
}

func newRunProgress(total int) *runProgress {
	return &runProgress{total: total}
}

func (p *runProgress) percent() float64 {
	if p == nil || p.total <= 0 {
		return 0
	}
	pct := float64(p.completed.Load()) / float64(p.total)
	if pct > 1 {
		pct = 1
	}
	return pct
}

const resultsDirName = "results"

func itemJSON(row resultRow) ([]byte, error) {
	return json.MarshalIndent(row.raw, "", "  ")
}

func doWriteItem(row resultRow) string {
	data, err := itemJSON(row)
	if err != nil {
		return "✗ " + err.Error()
	}
	name := sanitizeFilename(row.target) + ".json"
	if err := os.WriteFile(name, data, 0o600); err != nil {
		return "✗ " + err.Error()
	}
	return "✓ wrote " + name
}

func doWriteAllItems(rows []resultRow) string {
	if err := os.MkdirAll(resultsDirName, 0o750); err != nil {
		return "✗ " + err.Error()
	}
	for i, row := range rows {
		data, err := itemJSON(row)
		if err != nil {
			return "✗ " + err.Error()
		}
		name := fmt.Sprintf("%03d-%s.json", i+1, sanitizeFilename(row.target))
		if err := os.WriteFile(filepath.Join(resultsDirName, name), data, 0o600); err != nil {
			return "✗ " + err.Error()
		}
	}
	return fmt.Sprintf("✓ wrote %d item(s) to %s/", len(rows), resultsDirName)
}
