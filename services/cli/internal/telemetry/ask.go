package telemetry

import (
	"bufio"
	"fmt"
	"io"
	"strings"

	"golang.org/x/term"
)

const Notice = `  Sent:        run results, counts, the features used and your operating system,
               with a random ID so installs can be counted
  Never sent:  URLs, domains, queries, headers, provider names, credentials,
               error messages, file paths

Stats are stored in PostHog (EU).`

func (r *Recorder) AskOnce(stdin io.Reader, stdout, stderr io.Writer) {
	if r.Destination.Key != "" {
		r.Consent.askOnce(stdin, stdout, stderr)
	}
}

func (c *Consent) askOnce(stdin io.Reader, stdout, stderr io.Writer) {
	if !isTerminal(stdin) || !isTerminal(stdout) || !isTerminal(stderr) {
		return
	}
	if isSet(c.Getenv("CI")) {
		return
	}
	if !c.State().ask {
		return
	}
	c.ask(stdin, stderr)
}

func (c *Consent) ask(stdin io.Reader, stderr io.Writer) {
	fmt.Fprintf(stderr, "\nHelp improve pobear by sharing usage stats?\n\n%s\n\nSend usage stats? [y/N] ", Notice)

	answer, err := bufio.NewReader(stdin).ReadString('\n')
	if err != nil {
		fmt.Fprint(stderr, "\nNo answer, so telemetry stays off for now.\n\n")
		return
	}
	enabled := saidYes(answer)
	if err := c.Save(enabled); err != nil {
		fmt.Fprintf(stderr, "pobear: warning: couldn't save your answer, so telemetry stays off: %v\n\n", err)
		return
	}
	if enabled {
		fmt.Fprint(stderr, "Telemetry is on. Turn it off any time: pobear telemetry off\n\n")
		return
	}
	fmt.Fprint(stderr, "Telemetry is off. Turn it on any time: pobear telemetry on\n\n")
}

func saidYes(answer string) bool {
	switch strings.ToLower(strings.TrimSpace(answer)) {
	case "y", "yes":
		return true
	}
	return false
}

func isTerminal(stream any) bool {
	f, ok := stream.(interface{ Fd() uintptr })
	return ok && term.IsTerminal(int(f.Fd()))
}
