package mcpserver

import (
	"errors"
	"strings"
)

var flagNames = strings.NewReplacer(
	"--proxy ", "proxy ",
	"--provider ", "provider ",
	"--ladder ", "ladder ",
	"--template ", "template ",
	"--css ", "css ",
	"--header ", "headers ",
	"--expect ", "expect ",
	"pass --opt ", "set options.",
	"=<value> to choose", " to choose",
	": pass --query instead of a URL", "; scrape only takes URLs",
)

func toolError(err error) error {
	return errors.New(flagNames.Replace(err.Error()))
}

func toolWarnings(warnings []string) []string {
	for i, w := range warnings {
		warnings[i] = flagNames.Replace(w)
	}
	return warnings
}
