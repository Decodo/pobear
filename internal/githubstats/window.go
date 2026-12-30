package main

import (
	"fmt"
	"slices"
	"time"
)

const (
	day                = 24 * time.Hour
	trafficHistoryDays = 14
)

type trafficWindow struct {
	first time.Time
	last  time.Time
}

func lastDays(now time.Time, days int) trafficWindow {
	today := now.UTC().Truncate(day)
	return trafficWindow{first: today.Add(-time.Duration(days) * day), last: today.Add(-day)}
}

func daysSince(now, lastRun time.Time, atLeast int) trafficWindow {
	window := lastDays(now, trafficHistoryDays)
	first := earlier(lastRun.UTC().Truncate(day), lastDays(now, atLeast).first)
	if first.After(window.first) {
		window.first = first
	}
	return window
}

func (w trafficWindow) contains(at time.Time) bool {
	return !at.Before(w.first) && !at.After(w.last)
}

func (w trafficWindow) missingDays(stats repoStats) ([]string, error) {
	var missing []string
	for at := w.first; !at.After(w.last); at = at.Add(day) {
		for _, list := range []struct {
			name string
			days []trafficDay
		}{{"views", stats.views}, {"clones", stats.clones}} {
			if slices.ContainsFunc(list.days, func(d trafficDay) bool { return d.Day.Equal(at) }) {
				continue
			}
			if at.Equal(w.last) {
				return nil, fmt.Errorf("GitHub has no %s for %s yet, try again later", list.name, at.Format(time.DateOnly))
			}
			missing = append(missing, list.name+" on "+at.Format(time.DateOnly))
		}
	}
	return missing, nil
}

func (w trafficWindow) String() string {
	if w.first.After(w.last) {
		return "none, already sent"
	}
	if w.first.Equal(w.last) {
		return w.first.Format(time.DateOnly)
	}
	return w.first.Format(time.DateOnly) + " to " + w.last.Format(time.DateOnly)
}

func earlier(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}
