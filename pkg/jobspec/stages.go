package jobspec

import (
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"

	"github.com/andybalholm/cascadia"

	"github.com/Decodo/pobear/pkg/utils"
)

func parseStages(root map[string]any, mode Mode) ([]Stage, *ValidationError) {
	raw, ok := root["stages"]
	if !ok {
		return []Stage{}, nil
	}
	list, ok := raw.([]any)
	if !ok {
		return nil, utils.Errorf("stages", "`stages` must be a list")
	}

	stages := make([]Stage, 0, len(list))
	for i, item := range list {
		field := fmt.Sprintf("stages[%d]", i)
		m, err := utils.AsMapping(item, field, "use", "fields", "id", "includeTags", "excludeTags")
		if err != nil {
			return nil, err
		}

		use, _ := m["use"].(string)
		switch use {
		case "raw", "markdown", "markdown-only-main":
		case "css":
			if _, ok := m["fields"]; !ok {
				return nil, utils.Errorf(field+".fields", "`%s.fields` is required for a `css` stage", field)
			}
		case "plugin":
			if mode != ModeRPC {
				return nil, utils.Errorf(field+".use", "`%s.use: plugin` is only allowed under `__rpc` mode", field)
			}
		default:
			return nil, utils.Errorf(field+".use", "`%s.use` must be one of `raw`, `markdown`, `markdown-only-main`, `css`, `plugin`, got %q", field, use)
		}

		stage := Stage{Use: use}
		if fieldsRaw, ok := m["fields"]; ok {
			fields, err := parseStringMap(fieldsRaw, field+".fields")
			if err != nil {
				return nil, err
			}
			if use == "css" {
				if err := checkCSSSelectors(fields, field+".fields"); err != nil {
					return nil, err
				}
			}
			stage.Fields = fields
		}
		if idRaw, ok := m["id"]; ok {
			stage.ID, _ = idRaw.(string)
		}
		if stage.IncludeTags, err = parseTagFilter(m, "includeTags", field, use); err != nil {
			return nil, err
		}
		if stage.ExcludeTags, err = parseTagFilter(m, "excludeTags", field, use); err != nil {
			return nil, err
		}

		stages = append(stages, stage)
	}

	if err := checkStageDataKeyCollisions(stages); err != nil {
		return nil, err
	}

	return stages, nil
}

func checkStageDataKeyCollisions(stages []Stage) *ValidationError {
	claimedBy := make(map[string]int)
	for i, s := range stages {
		for _, key := range stageDataKeys(s) {
			if prev, collided := claimedBy[key]; collided {
				field := fmt.Sprintf("stages[%d]", i)
				return utils.Errorf(field,
					"`%s` (%s) writes data key %q, already written by `stages[%d]` (%s) -- data keys must be unique across stages",
					field, s.Use, key, prev, stages[prev].Use)
			}
			claimedBy[key] = i
		}
	}
	return nil
}

func checkCSSSelectors(fields map[string]string, field string) *ValidationError {
	for _, name := range slices.Sorted(maps.Keys(fields)) {
		selector, _, _ := strings.Cut(fields[name], "@")
		if _, err := cascadia.Compile(selector); err != nil {
			return utils.Errorf(field+"."+name, "`%s.%s` is not a valid CSS selector: %v", field, name, err)
		}
	}
	return nil
}

func parseTagFilter(m map[string]any, key, stageField, use string) ([]string, *ValidationError) {
	raw, ok := m[key]
	if !ok {
		return nil, nil
	}
	field := stageField + "." + key
	if use != "markdown" && use != "markdown-only-main" {
		return nil, utils.Errorf(field, "`%s` is only allowed on `markdown` and `markdown-only-main` stages", field)
	}
	list, ok := raw.([]any)
	if !ok {
		return nil, utils.Errorf(field, "`%s` must be a list of CSS selectors", field)
	}
	if len(list) == 0 {
		return nil, nil
	}
	selectors := make([]string, 0, len(list))
	for _, item := range list {
		s, ok := item.(string)
		if !ok {
			return nil, utils.Errorf(field, "`%s` entries must be strings, got %v", field, item)
		}
		if _, err := cascadia.Compile(s); err != nil {
			return nil, utils.Errorf(field, "`%s` has an invalid CSS selector %q: %v", field, s, err)
		}
		selectors = append(selectors, s)
	}
	return selectors, nil
}

func stageDataKeys(s Stage) []string {
	switch s.Use {
	case "raw", "markdown", "markdown-only-main":
		return []string{s.Use}
	case "css":
		keys := make([]string, 0, len(s.Fields))
		for k := range s.Fields {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		return keys
	default:
		return nil
	}
}

func parseStringMap(raw any, field string) (map[string]string, *ValidationError) {
	m, ok := raw.(map[string]any)
	if !ok {
		return nil, utils.Errorf(field, "`%s` must be a mapping", field)
	}
	out := make(map[string]string, len(m))
	for k, v := range m {
		s, ok := v.(string)
		if !ok {
			return nil, utils.Errorf(field, "`%s.%s` must be a string", field, k)
		}
		out[k] = s
	}
	return out, nil
}
