package browser

import (
	"encoding/json"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/Decodo/pobear/pkg/utils"
)

type ValidationError = utils.ValidationError

type Manifest struct {
	Name        string
	Command     []string
	Env         map[string]string
	Settings    map[string]any
	Concurrency int
	Dir         string

	Executable       string
	Args             []string
	UserAgentReplace map[string]string
}

func (m *Manifest) Scripted() bool {
	return len(m.Command) > 0
}

var nameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)

var chromiumOnly = []string{"executable", "args", "cdp"}

func Parse(data []byte) (*Manifest, error) {
	var doc any
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, utils.Errorf("$document", "manifest document is not valid YAML: %v", err)
	}
	root, ok := doc.(map[string]any)
	if !ok {
		return nil, utils.Errorf("$document", "manifest document must be a mapping")
	}
	if verr := utils.CheckUnknownKeys(root, "", "name", "command", "env", "settings", "concurrency", "executable", "args", "cdp"); verr != nil {
		return nil, verr
	}

	m := &Manifest{}
	name, ok := root["name"].(string)
	if !ok || !nameRe.MatchString(name) {
		return nil, utils.Errorf("name", "`name` is required: lowercase letters, digits, `-` and `_`, got %v", root["name"])
	}
	if name == "off" {
		return nil, utils.Errorf("name", "`name` can't be `off`, which means no browser in the wizard")
	}
	m.Name = name

	var verr *ValidationError
	if m.Env, verr = stringMap(root["env"], "env"); verr != nil {
		return nil, verr
	}

	if _, scripted := root["command"]; scripted {
		verr = parseScripted(root, m)
	} else {
		verr = parseChromium(root, m)
	}
	if verr != nil {
		return nil, verr
	}
	return m, nil
}

func parseScripted(root map[string]any, m *Manifest) *ValidationError {
	for _, key := range chromiumOnly {
		if _, ok := root[key]; ok {
			return utils.Errorf(key, "`%s` applies only to Chromium browsers; a browser with `command` is configured through `settings`", key)
		}
	}
	command, verr := stringList(root["command"], "command")
	if verr != nil {
		return verr
	}
	if len(command) == 0 || strings.TrimSpace(command[0]) == "" {
		return utils.Errorf("command", "`command` must name the adapter to run")
	}
	m.Command = command
	if raw, ok := root["settings"]; ok {
		settings, ok := raw.(map[string]any)
		if !ok {
			return utils.Errorf("settings", "`settings` must be a mapping")
		}
		if _, err := json.Marshal(settings); err != nil || !textKeys(settings) {
			return utils.Errorf("settings", "`settings` is sent to the adapter as JSON, so its keys must be text and its numbers finite")
		}
		m.Settings = settings
	}
	m.Concurrency = 1
	if raw, ok := root["concurrency"]; ok {
		n, ok := raw.(int)
		if !ok || n < 1 {
			return utils.Errorf("concurrency", "`concurrency` must be a whole number of at least 1, got %v", raw)
		}
		m.Concurrency = n
	}
	return nil
}

func parseChromium(root map[string]any, m *Manifest) *ValidationError {
	if _, ok := root["settings"]; ok {
		return utils.Errorf("settings", "`settings` is sent to an adapter script, so it needs `command`")
	}
	if _, ok := root["concurrency"]; ok {
		return utils.Errorf("concurrency", "`concurrency` is the number of pages an adapter script handles at once, so it needs `command`")
	}
	if raw, ok := root["executable"]; ok {
		executable, ok := raw.(string)
		if !ok || strings.TrimSpace(executable) == "" {
			return utils.Errorf("executable", "`executable` must be a path; leave it out to use the installed Chrome or Chromium")
		}
		m.Executable = executable
	}
	var verr *ValidationError
	if m.Args, verr = stringList(root["args"], "args"); verr != nil {
		return verr
	}
	for i, arg := range m.Args {
		name, _, _ := strings.Cut(arg, "=")
		if !strings.HasPrefix(name, "--") || name == "--" {
			return utils.Errorf("args", "`args[%d]` must be a Chromium flag starting with `--`, got %q", i, arg)
		}
	}
	raw, ok := root["cdp"]
	if !ok {
		return nil
	}
	cdp, verr := utils.AsMapping(raw, "cdp", "userAgent")
	if verr != nil {
		return verr
	}
	if raw, ok := cdp["userAgent"]; ok {
		userAgent, verr := utils.AsMapping(raw, "cdp.userAgent", "replace")
		if verr != nil {
			return verr
		}
		if m.UserAgentReplace, verr = stringMap(userAgent["replace"], "cdp.userAgent.replace"); verr != nil {
			return verr
		}
		if _, ok := m.UserAgentReplace[""]; ok {
			return utils.Errorf("cdp.userAgent.replace", "`cdp.userAgent.replace` has an empty text to replace")
		}
	}
	return nil
}

func textKeys(v any) bool {
	switch v := v.(type) {
	case map[any]any:
		return false
	case map[string]any:
		for _, item := range v {
			if !textKeys(item) {
				return false
			}
		}
	case []any:
		for _, item := range v {
			if !textKeys(item) {
				return false
			}
		}
	}
	return true
}

func stringList(raw any, field string) ([]string, *ValidationError) {
	if raw == nil {
		return nil, nil
	}
	items, ok := raw.([]any)
	if !ok {
		return nil, utils.Errorf(field, "`%s` must be a list of strings", field)
	}
	out := make([]string, len(items))
	for i, item := range items {
		s, ok := item.(string)
		if !ok {
			return nil, utils.Errorf(field, "`%s[%d]` must be a string, got %v", field, i, item)
		}
		out[i] = s
	}
	return out, nil
}

func stringMap(raw any, field string) (map[string]string, *ValidationError) {
	if raw == nil {
		return nil, nil
	}
	m, ok := raw.(map[string]any)
	if !ok {
		return nil, utils.Errorf(field, "`%s` must be a mapping of strings", field)
	}
	out := make(map[string]string, len(m))
	for _, k := range utils.SortedKeys(m) {
		s, ok := m[k].(string)
		if !ok {
			return nil, utils.Errorf(field+"."+k, "`%s.%s` must be a string, got %v (quote it)", field, k, m[k])
		}
		out[k] = s
	}
	return out, nil
}
