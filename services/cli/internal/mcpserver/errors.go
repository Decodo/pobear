package mcpserver

import (
	"errors"
	"strings"

	"github.com/Decodo/pobear/services/cli/internal/command"
)

var flagNames = strings.NewReplacer(
	"--proxy ", "proxy ",
	"--provider ", "provider ",
	"--ladder ", "ladder ",
	"--template ", "template ",
	"--css ", "css ",
	"--header ", "headers ",
	"--expect ", "expect ",
	"--extract ", "extract ",
	"--include-tags ", "includeTags ",
	"--exclude-tags ", "excludeTags ",
	"--render ", "render ",
	"--browser ", "browser ",
	"--geo ", "geo ",
	"--timeout ", "timeout ",
	"--depth ", "depth ",
	"--max-pages ", "maxPages ",
	"--max-duration ", "maxDuration ",
	"--scope ", "scope ",
	"--include ", "include ",
	"--exclude ", "exclude ",
	"pass --opt ", "set options.",
	"--opt ", "options ",
	"=<value> to choose", " to choose",
	": pass --query instead of a URL", "; scrape only takes URLs",
)

func toolError(err error) error {
	return errors.New(command.MapUnquoted(err.Error(), flagNames.Replace))
}

func toolWarnings(warnings []string) []string {
	for i, w := range warnings {
		warnings[i] = command.MapUnquoted(w, flagNames.Replace)
	}
	return warnings
}
