package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

const (
	releasesPerPage = 100
	checksumsFile   = "checksums.txt"
	countsQuery     = `query($owner: String!, $name: String!) {
  repository(owner: $owner, name: $name) {
    stargazerCount
    forkCount
    watchers { totalCount }
    issues(states: OPEN) { totalCount }
    pullRequests(states: OPEN) { totalCount }
  }
}`
)

var (
	platforms    = []string{"darwin_amd64", "darwin_arm64", "linux_amd64", "linux_arm64", "windows_amd64", "windows_arm64"}
	assetPattern = regexp.MustCompile(`_(` + strings.Join(platforms, "|") + `)\.(?:tar\.gz|zip)$`)
)

type githubClient struct {
	http         *http.Client
	apiURL       string
	owner        string
	name         string
	token        string
	trafficToken string
}

type repoStats struct {
	counts        repoCounts
	downloads     map[string]int
	unknownAssets []string
	views         []trafficDay
	clones        []trafficDay
}

type repoCounts struct {
	stars            int
	forks            int
	watchers         int
	openIssues       int
	openPullRequests int
}

type trafficDay struct {
	Day     time.Time `json:"timestamp"`
	Count   int       `json:"count"`
	Uniques int       `json:"uniques"`
}

func splitRepo(repo string) (owner, name string, err error) {
	owner, name, ok := strings.Cut(repo, "/")
	if !ok || owner == "" || name == "" || strings.Contains(name, "/") {
		return "", "", fmt.Errorf("repository %q must be owner/name", repo)
	}
	return owner, name, nil
}

func (c *githubClient) collect(ctx context.Context) (repoStats, error) {
	var stats repoStats
	var err error
	if stats.counts, err = c.repoCounts(ctx); err != nil {
		return repoStats{}, fmt.Errorf("reading repository counts: %w", err)
	}
	if stats.downloads, stats.unknownAssets, err = c.releaseDownloads(ctx); err != nil {
		return repoStats{}, fmt.Errorf("reading release downloads: %w", err)
	}
	if stats.views, err = c.traffic(ctx, "views"); err != nil {
		return repoStats{}, fmt.Errorf("reading views: %w", err)
	}
	if stats.clones, err = c.traffic(ctx, "clones"); err != nil {
		return repoStats{}, fmt.Errorf("reading clones: %w", err)
	}
	return stats, nil
}

func (c *githubClient) repoCounts(ctx context.Context) (repoCounts, error) {
	type total struct {
		TotalCount int `json:"totalCount"`
	}
	var response struct {
		Data struct {
			Repository *struct {
				StargazerCount int   `json:"stargazerCount"`
				ForkCount      int   `json:"forkCount"`
				Watchers       total `json:"watchers"`
				Issues         total `json:"issues"`
				PullRequests   total `json:"pullRequests"`
			} `json:"repository"`
		} `json:"data"`
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	request := map[string]any{
		"query":     countsQuery,
		"variables": map[string]string{"owner": c.owner, "name": c.name},
	}
	if err := c.do(ctx, http.MethodPost, "/graphql", c.token, request, &response); err != nil {
		return repoCounts{}, err
	}
	if len(response.Errors) > 0 {
		return repoCounts{}, errors.New(response.Errors[0].Message)
	}
	repository := response.Data.Repository
	if repository == nil {
		return repoCounts{}, errors.New("GitHub returned no repository")
	}
	return repoCounts{
		stars:            repository.StargazerCount,
		forks:            repository.ForkCount,
		watchers:         repository.Watchers.TotalCount,
		openIssues:       repository.Issues.TotalCount,
		openPullRequests: repository.PullRequests.TotalCount,
	}, nil
}

func (c *githubClient) releaseDownloads(ctx context.Context) (downloads map[string]int, unknown []string, err error) {
	downloads = make(map[string]int, len(platforms))
	for _, platform := range platforms {
		downloads[platform] = 0
	}
	for page := 1; ; page++ {
		var releases []struct {
			Draft  bool `json:"draft"`
			Assets []struct {
				Name          string `json:"name"`
				DownloadCount int    `json:"download_count"`
			} `json:"assets"`
		}
		path := fmt.Sprintf("%s/releases?per_page=%d&page=%d", c.repoPath(), releasesPerPage, page)
		if err := c.do(ctx, http.MethodGet, path, c.token, nil, &releases); err != nil {
			return nil, nil, err
		}
		for _, release := range releases {
			if release.Draft {
				continue
			}
			for _, asset := range release.Assets {
				if asset.Name == checksumsFile {
					continue
				}
				match := assetPattern.FindStringSubmatch(asset.Name)
				if match == nil {
					unknown = append(unknown, asset.Name)
					continue
				}
				downloads[match[1]] += asset.DownloadCount
			}
		}
		if len(releases) < releasesPerPage {
			return downloads, unknown, nil
		}
	}
}

func (c *githubClient) traffic(ctx context.Context, kind string) ([]trafficDay, error) {
	var response map[string]json.RawMessage
	if err := c.do(ctx, http.MethodGet, c.repoPath()+"/traffic/"+kind+"?per=day", c.trafficToken, nil, &response); err != nil {
		return nil, err
	}
	raw, ok := response[kind]
	if !ok {
		return nil, fmt.Errorf("the response has no %q list", kind)
	}
	var days []trafficDay
	if err := json.Unmarshal(raw, &days); err != nil {
		return nil, fmt.Errorf("decoding the %q list: %w", kind, err)
	}
	return days, nil
}

func (c *githubClient) lastSuccessfulRun(ctx context.Context, workflow string) (time.Time, error) {
	var response struct {
		WorkflowRuns []struct {
			Event        string    `json:"event"`
			RunStartedAt time.Time `json:"run_started_at"`
		} `json:"workflow_runs"`
	}
	path := c.repoPath() + "/actions/workflows/" + url.PathEscape(workflow) + "/runs?status=success&branch=main&per_page=100"
	if err := c.do(ctx, http.MethodGet, path, c.token, nil, &response); err != nil {
		return time.Time{}, err
	}
	var last time.Time
	for _, run := range response.WorkflowRuns {
		if (run.Event == "schedule" || run.Event == "workflow_dispatch") && run.RunStartedAt.After(last) {
			last = run.RunStartedAt
		}
	}
	return last, nil
}

func (c *githubClient) repoPath() string {
	return "/repos/" + c.owner + "/" + c.name
}

func (c *githubClient) do(ctx context.Context, method, path, token string, body, into any) error {
	var reader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(encoded)
	}
	request, err := http.NewRequestWithContext(ctx, method, strings.TrimSuffix(c.apiURL, "/")+path, reader)
	if err != nil {
		return err
	}
	request.Header.Set("Accept", "application/vnd.github+json")
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("X-GitHub-Api-Version", "2022-11-28")

	response, err := c.http.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	data, err := io.ReadAll(response.Body)
	if err != nil {
		return fmt.Errorf("reading the response: %w", err)
	}
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("GitHub answered %s%s", response.Status, errorMessage(data))
	}
	if err := json.Unmarshal(data, into); err != nil {
		return fmt.Errorf("decoding the response: %w", err)
	}
	return nil
}

func errorMessage(body []byte) string {
	var response struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(body, &response) != nil || response.Message == "" {
		return ""
	}
	return ": " + response.Message
}
