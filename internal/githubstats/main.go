package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"time"
)

const (
	defaultAPIURL  = "https://api.github.com"
	requestTimeout = 30 * time.Second
)

type options struct {
	repo     string
	days     int
	workflow string
	push     bool
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	err := run(ctx, os.Args[1:], os.Getenv, time.Now(), os.Stdout, os.Stderr)
	if errors.Is(err, flag.ErrHelp) {
		return
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "githubstats:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, getenv func(string) string, now time.Time, stdout, stderr io.Writer) error {
	opts, err := parseOptions(args, stderr)
	if err != nil {
		return err
	}
	client, err := newGitHubClient(opts.repo, getenv)
	if err != nil {
		return err
	}
	var target *pusher
	if opts.push {
		if target, err = newPusher(getenv); err != nil {
			return err
		}
	}

	window := lastDays(now, trafficHistoryDays)
	switch {
	case opts.workflow != "":
		lastRun, err := client.lastSuccessfulRun(ctx, opts.workflow)
		if err != nil {
			return fmt.Errorf("reading the last successful run: %w", err)
		}
		window = daysSince(now, lastRun, opts.days)
	case opts.days > 0:
		window = lastDays(now, opts.days)
	}

	stats, err := client.collect(ctx)
	if err != nil {
		return err
	}
	for _, name := range stats.unknownAssets {
		fmt.Fprintf(stderr, "githubstats: warning: release file %q matches no known platform, not counted\n", name)
	}
	missing, err := window.missingDays(stats)
	if err != nil {
		return err
	}
	if len(missing) > 0 {
		fmt.Fprintf(stderr, "githubstats: warning: GitHub has no traffic for %s\n", strings.Join(missing, ", "))
	}

	result := samples(stats, window, now)
	if target == nil {
		_, err = io.WriteString(stdout, render(result))
		return err
	}
	if err := target.push(ctx, render(result)); err != nil {
		return fmt.Errorf("sending the metrics: %w", err)
	}
	fmt.Fprintf(stdout, "sent %d samples, traffic days: %s\n", len(result), window)
	return nil
}

func parseOptions(args []string, stderr io.Writer) (options, error) {
	var opts options
	flags := flag.NewFlagSet("githubstats", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.StringVar(&opts.repo, "repo", "Decodo/pobear", "GitHub repository to read, as owner/name")
	flags.IntVar(&opts.days, "days", 0, "finished days of traffic to send, 1 to 14 (default 14); with -workflow, at least this many")
	flags.StringVar(&opts.workflow, "workflow", "", "send the traffic days since this workflow file last succeeded on main, or 14 if it never did")
	flags.BoolVar(&opts.push, "push", false, "send the metrics to METRICS_IMPORT_URL instead of printing them")
	if err := flags.Parse(args); err != nil {
		return options{}, err
	}
	if flags.NArg() > 0 {
		return options{}, fmt.Errorf("unexpected argument %q", flags.Arg(0))
	}
	daysSet := false
	flags.Visit(func(f *flag.Flag) { daysSet = daysSet || f.Name == "days" })
	if daysSet && (opts.days < 1 || opts.days > trafficHistoryDays) {
		return options{}, fmt.Errorf("-days must be between 1 and %d, got %d", trafficHistoryDays, opts.days)
	}
	return opts, nil
}

func newGitHubClient(repo string, getenv func(string) string) (*githubClient, error) {
	owner, name, err := splitRepo(repo)
	if err != nil {
		return nil, err
	}
	token := getenv("GITHUB_TOKEN")
	if token == "" {
		return nil, errors.New("GITHUB_TOKEN is not set")
	}
	trafficToken := getenv("GITHUB_TRAFFIC_TOKEN")
	if trafficToken == "" {
		trafficToken = token
	}
	apiURL := getenv("GITHUB_API_URL")
	if apiURL == "" {
		apiURL = defaultAPIURL
	}
	return &githubClient{
		http:         &http.Client{Timeout: requestTimeout},
		apiURL:       apiURL,
		owner:        owner,
		name:         name,
		token:        token,
		trafficToken: trafficToken,
	}, nil
}
