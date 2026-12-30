package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const (
	countsJSON = `{"data":{"repository":{"stargazerCount":118,"forkCount":3,"watchers":{"totalCount":7},"issues":{"totalCount":4},"pullRequests":{"totalCount":2}}}}`
	viewsJSON  = `{"count":36,"uniques":9,"views":[{"timestamp":"2026-12-28T00:00:00Z","count":0,"uniques":0},{"timestamp":"2026-12-29T00:00:00Z","count":26,"uniques":4},{"timestamp":"2026-12-30T00:00:00Z","count":10,"uniques":5}]}`
	clonesJSON = `{"count":109,"uniques":41,"clones":[{"timestamp":"2026-12-28T00:00:00Z","count":35,"uniques":14},{"timestamp":"2026-12-29T00:00:00Z","count":74,"uniques":27}]}`
)

var testNow = time.Date(2026, 12, 30, 6, 17, 0, 0, time.UTC)

type fakeGitHub struct {
	replies map[string]string
	status  map[string]int
	tokens  map[string]string
}

func newFakeGitHub() *fakeGitHub {
	return &fakeGitHub{
		replies: map[string]string{
			"/graphql":                            countsJSON,
			"/repos/Decodo/pobear/releases":       releasesJSON(release{assets: map[string]int{"pobear_1.0.0_linux_amd64.tar.gz": 5}}),
			"/repos/Decodo/pobear/traffic/views":  viewsJSON,
			"/repos/Decodo/pobear/traffic/clones": clonesJSON,
		},
		status: map[string]int{},
		tokens: map[string]string{},
	}
}

func (f *fakeGitHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.tokens[r.URL.Path] = r.Header.Get("Authorization")
	if status := f.status[r.URL.Path]; status != 0 {
		w.WriteHeader(status)
	}
	key := r.URL.Path
	if page := r.URL.Query().Get("page"); page != "" && page != "1" {
		key += "#" + page
	}
	fmt.Fprint(w, f.replies[key])
}

type release struct {
	draft  bool
	assets map[string]int
}

func releasesJSON(releases ...release) string {
	list := make([]map[string]any, 0, len(releases))
	for _, r := range releases {
		assets := make([]map[string]any, 0, len(r.assets))
		for name, count := range r.assets {
			assets = append(assets, map[string]any{"name": name, "download_count": count})
		}
		list = append(list, map[string]any{"draft": r.draft, "assets": assets})
	}
	encoded, err := json.Marshal(list)
	if err != nil {
		panic(err)
	}
	return string(encoded)
}

func runAgainst(t *testing.T, github http.Handler, env map[string]string, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	server := httptest.NewServer(github)
	defer server.Close()
	getenv := func(key string) string {
		if value, ok := env[key]; ok {
			return value
		}
		return map[string]string{"GITHUB_TOKEN": "repo-token", "GITHUB_API_URL": server.URL}[key]
	}
	var out, errOut bytes.Buffer
	err = run(context.Background(), args, getenv, testNow, &out, &errOut)
	return out.String(), errOut.String(), err
}

func TestRunPrintsEveryMetric(t *testing.T) {
	stdout, stderr, err := runAgainst(t, newFakeGitHub(), nil, "-days", "2")
	if err != nil {
		t.Fatal(err)
	}
	want := `pobear_github_stars 118 1798611420000
pobear_github_forks 3 1798611420000
pobear_github_watchers 7 1798611420000
pobear_github_open_issues 4 1798611420000
pobear_github_open_pull_requests 2 1798611420000
pobear_github_release_downloads{platform="darwin_amd64"} 0 1798611420000
pobear_github_release_downloads{platform="darwin_arm64"} 0 1798611420000
pobear_github_release_downloads{platform="linux_amd64"} 5 1798611420000
pobear_github_release_downloads{platform="linux_arm64"} 0 1798611420000
pobear_github_release_downloads{platform="windows_amd64"} 0 1798611420000
pobear_github_release_downloads{platform="windows_arm64"} 0 1798611420000
pobear_github_views 0 1798416000000
pobear_github_views_unique 0 1798416000000
pobear_github_views 26 1798502400000
pobear_github_views_unique 4 1798502400000
pobear_github_clones 35 1798416000000
pobear_github_clones_unique 14 1798416000000
pobear_github_clones 74 1798502400000
pobear_github_clones_unique 27 1798502400000
`
	if stdout != want {
		t.Errorf("stdout:\n%s\nwant:\n%s", stdout, want)
	}
	if stderr != "" {
		t.Errorf("stderr = %q, want it empty", stderr)
	}
}

func TestReleaseDownloadsAreSummedPerPlatform(t *testing.T) {
	github := newFakeGitHub()
	firstPage := make([]release, releasesPerPage)
	firstPage[0] = release{assets: map[string]int{
		"pobear_1.1.0_linux_amd64.tar.gz": 7,
		"pobear_1.1.0_windows_arm64.zip":  2,
		"checksums.txt":                   50,
	}}
	firstPage[1] = release{draft: true, assets: map[string]int{"pobear_1.2.0_linux_amd64.tar.gz": 100}}
	github.replies["/repos/Decodo/pobear/releases"] = releasesJSON(firstPage...)
	github.replies["/repos/Decodo/pobear/releases#2"] = releasesJSON(release{assets: map[string]int{
		"pobear_0.1.2-canary.10_linux_amd64.tar.gz": 1,
		"pobear_0.1.2_freebsd_amd64.tar.gz":         9,
	}})

	stdout, stderr, err := runAgainst(t, github, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{
		`pobear_github_release_downloads{platform="linux_amd64"} 8 `,
		`pobear_github_release_downloads{platform="windows_arm64"} 2 `,
		`pobear_github_release_downloads{platform="darwin_arm64"} 0 `,
	} {
		if !strings.Contains(stdout, line) {
			t.Errorf("stdout has no %q:\n%s", line, stdout)
		}
	}
	if !strings.Contains(stderr, `"pobear_0.1.2_freebsd_amd64.tar.gz" matches no known platform`) {
		t.Errorf("stderr = %q, want a warning about the freebsd file", stderr)
	}
	if strings.Contains(stderr, "checksums.txt") {
		t.Errorf("stderr = %q, want nothing about checksums.txt", stderr)
	}
}

func TestTrafficUsesItsOwnTokenWhenSet(t *testing.T) {
	tests := map[string]struct {
		env         map[string]string
		wantTraffic string
	}{
		"separate token": {env: map[string]string{"GITHUB_TRAFFIC_TOKEN": "traffic-token"}, wantTraffic: "Bearer traffic-token"},
		"one token":      {wantTraffic: "Bearer repo-token"},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			github := newFakeGitHub()
			if _, _, err := runAgainst(t, github, test.env); err != nil {
				t.Fatal(err)
			}
			for path, want := range map[string]string{
				"/graphql":                            "Bearer repo-token",
				"/repos/Decodo/pobear/releases":       "Bearer repo-token",
				"/repos/Decodo/pobear/traffic/views":  test.wantTraffic,
				"/repos/Decodo/pobear/traffic/clones": test.wantTraffic,
			} {
				if got := github.tokens[path]; got != want {
					t.Errorf("%s got %q, want %q", path, got, want)
				}
			}
		})
	}
}

func TestRunPrintsNothingWhenAnythingFails(t *testing.T) {
	tests := map[string]struct {
		breakIt func(*fakeGitHub)
		env     map[string]string
		args    []string
		wantErr string
	}{
		"counts refused": {
			breakIt: func(f *fakeGitHub) {
				f.status["/graphql"], f.replies["/graphql"] = 401, `{"message":"Bad credentials"}`
			},
			wantErr: "reading repository counts: GitHub answered 401 Unauthorized: Bad credentials",
		},
		"graphql error in a 200": {
			breakIt: func(f *fakeGitHub) {
				f.replies["/graphql"] = `{"data":{"repository":null},"errors":[{"message":"Could not resolve to a Repository"}]}`
			},
			wantErr: "reading repository counts: Could not resolve to a Repository",
		},
		"empty graphql answer": {
			breakIt: func(f *fakeGitHub) { f.replies["/graphql"] = `{}` },
			wantErr: "GitHub returned no repository",
		},
		"releases down": {
			breakIt: func(f *fakeGitHub) { f.status["/repos/Decodo/pobear/releases"] = 502 },
			wantErr: "reading release downloads: GitHub answered 502 Bad Gateway",
		},
		"no traffic permission": {
			breakIt: func(f *fakeGitHub) {
				f.status["/repos/Decodo/pobear/traffic/views"] = 403
				f.replies["/repos/Decodo/pobear/traffic/views"] = `{"message":"Resource not accessible by integration"}`
			},
			wantErr: "reading views: GitHub answered 403 Forbidden: Resource not accessible by integration",
		},
		"last call broken": {
			breakIt: func(f *fakeGitHub) { f.replies["/repos/Decodo/pobear/traffic/clones"] = `<html>` },
			wantErr: "reading clones: decoding the response",
		},
		"traffic without its list": {
			breakIt: func(f *fakeGitHub) { f.replies["/repos/Decodo/pobear/traffic/clones"] = `{"count":0}` },
			wantErr: `reading clones: the response has no "clones" list`,
		},
		"no token": {
			env:     map[string]string{"GITHUB_TOKEN": ""},
			wantErr: "GITHUB_TOKEN is not set",
		},
		"bad repository": {
			args:    []string{"-repo", "pobear"},
			wantErr: `repository "pobear" must be owner/name`,
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			github := newFakeGitHub()
			if test.breakIt != nil {
				test.breakIt(github)
			}
			stdout, _, err := runAgainst(t, github, test.env, test.args...)
			if err == nil || !strings.Contains(err.Error(), test.wantErr) {
				t.Errorf("error = %v, want it to contain %q", err, test.wantErr)
			}
			if stdout != "" {
				t.Errorf("stdout = %q, want it empty", stdout)
			}
		})
	}
}
