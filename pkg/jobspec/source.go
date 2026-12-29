package jobspec

import (
	"strings"
	"time"

	"github.com/bmatcuk/doublestar/v4"

	"github.com/Decodo/pobear/pkg/utils"
)

func parseSource(root map[string]any) (Source, *ValidationError) {
	raw, ok := root["source"]
	if !ok {
		return Source{}, utils.Errorf("source", "`source` is required")
	}
	m, err := utils.AsMapping(raw, "source", "urls", "queries", "crawl")
	if err != nil {
		return Source{}, err
	}

	var set []string
	for _, key := range []string{"urls", "queries", "crawl"} {
		if _, ok := m[key]; ok {
			set = append(set, key)
		}
	}
	if len(set) == 0 {
		return Source{}, utils.Errorf("source", "`source` must set exactly one of `urls`, `queries` or `crawl`, got none")
	}
	if len(set) > 1 {
		return Source{}, utils.Errorf("source", "`source` must set exactly one of `urls`, `queries` or `crawl`, got %s and `%s`", utils.BacktickList(set[:len(set)-1]), set[len(set)-1])
	}

	switch set[0] {
	case "urls":
		urls, err := parseURLList(m["urls"], "source.urls")
		if err != nil {
			return Source{}, err
		}
		return Source{URLs: urls}, nil
	case "queries":
		queries, err := parseQueryList(m["queries"], "source.queries")
		if err != nil {
			return Source{}, err
		}
		return Source{Queries: queries}, nil
	default:
		crawl, err := parseCrawlSource(m["crawl"])
		if err != nil {
			return Source{}, err
		}
		return Source{Crawl: crawl}, nil
	}
}

func parseQueryList(raw any, field string) ([]string, *ValidationError) {
	list, ok := raw.([]any)
	if !ok {
		return nil, utils.Errorf(field, "`%s` must be a list", field)
	}
	if len(list) == 0 {
		return nil, utils.Errorf(field, "`%s` must contain at least one query, got none", field)
	}
	return parseValidatedStringList(list, field,
		"`%s` entries must be strings (quote numbers such as product IDs), got %v",
		"`%s` entries must not be blank, got %q",
		func(s string) bool { return strings.TrimSpace(s) != "" })
}

func checkSourceFetch(source Source, fetch Fetch) *ValidationError {
	if len(source.Queries) == 0 {
		return nil
	}
	if len(fetch.Ladder.Steps) > 0 {
		return utils.Errorf("source.queries", "`source.queries` can't be combined with a list of steps in `fetch.ladder`; %s", defaultTemplateOnly)
	}
	if fetch.Use != "provider" {
		return utils.Errorf("fetch.use", "`source.queries` needs `fetch.use: provider`, got `%s`", fetch.Use)
	}
	return nil
}

func parseCrawlSource(raw any) (*CrawlSource, *ValidationError) {
	m, err := utils.AsMapping(raw, "source.crawl", "seeds", "depth", "maxPages", "maxDuration", "scope", "include", "exclude", "sitemap", "robots")
	if err != nil {
		return nil, err
	}

	seeds, err := parseURLList(m["seeds"], "source.crawl.seeds")
	if err != nil {
		return nil, err
	}

	depth, err := utils.GetInt(m, "depth", "source.crawl.depth", 0)
	if err != nil {
		return nil, err
	}
	if depth < 0 {
		return nil, utils.Errorf("source.crawl.depth", "`source.crawl.depth` must be >= 0, got %d", depth)
	}

	maxPages, err := utils.GetInt(m, "maxPages", "source.crawl.maxPages", 100)
	if err != nil {
		return nil, err
	}
	if maxPages <= 0 {
		return nil, utils.Errorf("source.crawl.maxPages", "`source.crawl.maxPages` must be > 0, got %d", maxPages)
	}

	maxDuration := utils.GetString(m, "maxDuration", "")
	if maxDuration != "" {
		d, err := time.ParseDuration(maxDuration)
		if err != nil {
			return nil, utils.Errorf("source.crawl.maxDuration", "`source.crawl.maxDuration` is not a valid duration: %q", maxDuration)
		}
		if d <= 0 {
			return nil, utils.Errorf("source.crawl.maxDuration", "`source.crawl.maxDuration` must be > 0, got %q", maxDuration)
		}
	}

	scope := utils.GetString(m, "scope", "same-host")
	if err := utils.EnumField("source.crawl.scope", scope, "same-host", "same-domain", "any"); err != nil {
		return nil, err
	}

	include, err := parseGlobList(m, "include", "source.crawl.include")
	if err != nil {
		return nil, err
	}
	exclude, err := parseGlobList(m, "exclude", "source.crawl.exclude")
	if err != nil {
		return nil, err
	}

	robots := utils.GetString(m, "robots", "respect")
	if err := utils.EnumField("source.crawl.robots", robots, "respect", "ignore"); err != nil {
		return nil, err
	}

	sitemap, err := utils.GetBool(m, "sitemap", "source.crawl.sitemap", false)
	if err != nil {
		return nil, err
	}

	return &CrawlSource{
		Seeds:       seeds,
		Depth:       depth,
		MaxPages:    maxPages,
		MaxDuration: maxDuration,
		Scope:       scope,
		Include:     include,
		Exclude:     exclude,
		Sitemap:     sitemap,
		Robots:      robots,
	}, nil
}

func parseURLList(raw any, field string) ([]string, *ValidationError) {
	list, _ := raw.([]any)
	if len(list) == 0 {
		return nil, utils.Errorf(field, "`%s` must contain at least one URL, got none", field)
	}
	return parseValidatedStringList(list, field,
		"`%s` must be absolute `http`/`https` URLs, got %v",
		"`%s` must be absolute `http`/`https` URLs, got %q",
		utils.IsAbsoluteHTTPURL)
}

func parseGlobList(m map[string]any, key, field string) ([]string, *ValidationError) {
	raw, ok := m[key]
	if !ok {
		return []string{}, nil
	}
	list, ok := raw.([]any)
	if !ok {
		return nil, utils.Errorf(field, "`%s` must be a list", field)
	}
	return parseValidatedStringList(list, field,
		"`%s` is not a valid glob pattern: %v",
		"`%s` is not a valid glob pattern: %q",
		doublestar.ValidatePattern)
}

func parseValidatedStringList(list []any, field, wrongTypeMsg, invalidMsg string, valid func(s string) bool) ([]string, *ValidationError) {
	items := make([]string, 0, len(list))
	for _, item := range list {
		s, ok := item.(string)
		if !ok {
			return nil, utils.Errorf(field, wrongTypeMsg, field, item)
		}
		if !valid(s) {
			return nil, utils.Errorf(field, invalidMsg, field, s)
		}
		items = append(items, s)
	}
	return items, nil
}
