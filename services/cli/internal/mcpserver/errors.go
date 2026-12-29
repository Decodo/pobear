package mcpserver

import (
	"errors"
	"regexp"
	"strconv"
	"strings"

	"github.com/Decodo/pobear/services/cli/internal/command"
)

var (
	phrases = strings.NewReplacer(
		": pass --query instead of a URL", "; scrape only takes URLs",
	)
	providerOptionHint = regexp.MustCompile(`pass --opt ([\w-]+)\.([^\s=]+)=<value> to choose`)
	optionHint         = regexp.MustCompile(`pass --opt ([^\s=]+)=<value> to choose`)
	ladderExample      = regexp.MustCompile(`--ladder=([\w+,-]+)`)
	flagName           = regexp.MustCompile(`--[a-z]+(-[a-z]+)*`)
)

var inputNames = map[string]string{
	"--proxy":        "proxy",
	"--profile":      "profile",
	"--provider":     "provider",
	"--ladder":       "ladder",
	"--template":     "template",
	"--css":          "css",
	"--header":       "headers",
	"--expect":       "expect",
	"--extract":      "extract",
	"--include-tags": "includeTags",
	"--exclude-tags": "excludeTags",
	"--render":       "render",
	"--browser":      "browser",
	"--geo":          "geo",
	"--opt":          "options",
	"--timeout":      "timeout",
	"--depth":        "depth",
	"--max-pages":    "maxPages",
	"--max-duration": "maxDuration",
	"--scope":        "scope",
	"--include":      "include",
	"--exclude":      "exclude",
}

func toolError(err error) error {
	return errors.New(command.MapUnquoted(err.Error(), nameInputs))
}

func toolWarnings(warnings []string) []string {
	for i, w := range warnings {
		warnings[i] = command.MapUnquoted(w, nameInputs)
	}
	return warnings
}

func nameInputs(s string) string {
	s = phrases.Replace(s)
	s = providerOptionHint.ReplaceAllString(s, "set providers.$1.options.$2 to choose")
	s = optionHint.ReplaceAllString(s, "set options.$1 to choose")
	s = ladderExample.ReplaceAllStringFunc(s, func(example string) string {
		steps := strings.Split(strings.TrimPrefix(example, "--ladder="), ",")
		for i, step := range steps {
			steps[i] = strconv.Quote(step)
		}
		return "ladder=[" + strings.Join(steps, ", ") + "]"
	})
	return flagName.ReplaceAllStringFunc(s, func(flag string) string {
		if name, ok := inputNames[flag]; ok {
			return name
		}
		return flag
	})
}
