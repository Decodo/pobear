package main

import (
	"fmt"
	"strings"
	"time"
)

const metricPrefix = "pobear_github_"

type sample struct {
	name     string
	platform string
	value    int
	at       time.Time
}

func samples(stats repoStats, window trafficWindow, now time.Time) []sample {
	result := []sample{
		{name: "stars", value: stats.counts.stars, at: now},
		{name: "forks", value: stats.counts.forks, at: now},
		{name: "watchers", value: stats.counts.watchers, at: now},
		{name: "open_issues", value: stats.counts.openIssues, at: now},
		{name: "open_pull_requests", value: stats.counts.openPullRequests, at: now},
	}
	for _, platform := range platforms {
		result = append(result, sample{name: "release_downloads", platform: platform, value: stats.downloads[platform], at: now})
	}
	result = append(result, trafficSamples("views", stats.views, window)...)
	return append(result, trafficSamples("clones", stats.clones, window)...)
}

func trafficSamples(name string, days []trafficDay, window trafficWindow) []sample {
	var result []sample
	for _, day := range days {
		if !window.contains(day.Day) {
			continue
		}
		result = append(result,
			sample{name: name, value: day.Count, at: day.Day},
			sample{name: name + "_unique", value: day.Uniques, at: day.Day},
		)
	}
	return result
}

func render(samples []sample) string {
	var text strings.Builder
	for _, s := range samples {
		labels := ""
		if s.platform != "" {
			labels = fmt.Sprintf("{platform=%q}", s.platform)
		}
		fmt.Fprintf(&text, "%s%s%s %d %d\n", metricPrefix, s.name, labels, s.value, s.at.UnixMilli())
	}
	return text.String()
}
