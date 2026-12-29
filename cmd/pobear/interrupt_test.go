//go:build unix

package main_test

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Decodo/pobear/internal/testutil/clitest"
)

const stopping = "pobear: stopping; press Ctrl-C again to quit now\n"

type pobearRun struct {
	cmd            *exec.Cmd
	dir            string
	stdout, stderr bytes.Buffer
}

func startPobear(t *testing.T, bin, dir string, args ...string) *pobearRun {
	t.Helper()
	for _, s := range []os.Signal{syscall.SIGINT, syscall.SIGHUP} {
		if signal.Ignored(s) {
			c := make(chan os.Signal, 1)
			signal.Notify(c, s)
			t.Cleanup(func() { signal.Stop(c) })
		}
	}
	tmp := filepath.Join(dir, "tmp")
	if err := os.MkdirAll(tmp, 0o750); err != nil {
		t.Fatal(err)
	}
	r := &pobearRun{cmd: exec.Command(bin, args...), dir: dir} //nolint:gosec // the test's own binary
	r.cmd.Dir = dir
	r.cmd.Env = append(os.Environ(), "HOME="+dir, "TMPDIR="+tmp, "POBEAR_BROWSERS_DIR="+dir)
	r.cmd.Stdout, r.cmd.Stderr = &r.stdout, &r.stderr
	if err := r.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.cmd.Process.Kill() })
	return r
}

func (r *pobearRun) signal(t *testing.T, s os.Signal) {
	t.Helper()
	if err := r.cmd.Process.Signal(s); err != nil {
		t.Fatal(err)
	}
}

func (r *pobearRun) wait(t *testing.T) *os.ProcessState {
	t.Helper()
	timer := time.AfterFunc(20*time.Second, func() { _ = r.cmd.Process.Kill() })
	defer timer.Stop()
	if err := r.cmd.Wait(); err != nil {
		if _, ok := errors.AsType[*exec.ExitError](err); !ok {
			t.Fatal(err)
		}
	}
	return r.cmd.ProcessState
}

func waitFor(t *testing.T, what string, ready <-chan struct{}) {
	t.Helper()
	select {
	case <-ready:
	case <-time.After(20 * time.Second):
		t.Fatalf("%s never happened", what)
	}
}

func stuckSite(t *testing.T) (site string, stuck <-chan struct{}) {
	t.Helper()
	reached := make(chan struct{}, 10)
	release := make(chan struct{})
	page := "<html><body><p>" + strings.Repeat("Some visible text. ", 5) + `</p><a href="/stuck">next</a></body></html>`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/stuck" {
			reached <- struct{}{}
			select {
			case <-release:
			case <-r.Context().Done():
			}
			return
		}
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, page)
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(func() { close(release) })
	return srv.URL, reached
}

func TestInterruptKeepsFinishedPages(t *testing.T) {
	bin := clitest.Build(t)
	tests := []struct {
		name     string
		args     string
		signal   syscall.Signal
		wantCode int
		output   string
	}{
		{name: "scrape, Ctrl-C", args: "scrape urls.txt -c 2", signal: syscall.SIGINT, wantCode: 130},
		{name: "scrape, SIGTERM", args: "scrape urls.txt -c 2", signal: syscall.SIGTERM, wantCode: 143},
		{name: "scrape, SIGHUP", args: "scrape urls.txt -c 2", signal: syscall.SIGHUP, wantCode: 129},
		{name: "crawl", args: "crawl {{site}}/ --depth 1 --fail-on-empty", signal: syscall.SIGINT, wantCode: 130},
		{name: "to a file", args: "scrape urls.txt -c 2 --out out.ndjson", signal: syscall.SIGINT, wantCode: 130, output: "out.ndjson"},
		{name: "to a folder", args: "scrape urls.txt -c 2 --out pages/", signal: syscall.SIGINT, wantCode: 130, output: "pages/0001.json"},
		{name: "job spec with a json sink", args: "run job.yaml", signal: syscall.SIGINT, wantCode: 130, output: "out.json"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			site, stuck := stuckSite(t)
			dir := t.TempDir()
			for name, content := range map[string]string{
				"urls.txt": site + "/\n" + site + "/stuck\n",
				"job.yaml": fmt.Sprintf("version: 1\nsource: {crawl: {seeds: [%q], depth: 1}}\nfetch: {use: local}\nsink: {use: json, path: out.json}\n", site+"/"),
			} {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			r := startPobear(t, bin, dir, strings.Fields(strings.ReplaceAll(tt.args, "{{site}}", site))...)
			waitFor(t, "the stuck request", stuck)
			time.Sleep(500 * time.Millisecond)

			r.signal(t, tt.signal)
			state := r.wait(t)

			if state.ExitCode() != tt.wantCode {
				t.Errorf("exit %v, want code %d", state, tt.wantCode)
			}
			lines := strings.SplitAfter(r.stderr.String(), "\n")
			if len(lines) != 3 || lines[0] != stopping || !strings.HasPrefix(lines[1], "fetched 1, errors 0, ") {
				t.Errorf("stderr = %q, want the stopping line and a summary without errors", &r.stderr)
			}
			if left, _ := os.ReadDir(filepath.Join(dir, "tmp")); len(left) != 0 {
				t.Errorf("temp files left: %v", left)
			}
			got := r.stdout.String()
			if tt.output != "" {
				data, err := os.ReadFile(filepath.Join(dir, tt.output)) //nolint:gosec // a file in the test's own folder
				if err != nil {
					t.Fatal(err)
				}
				got = string(data)
			}
			if !strings.Contains(got, "Some visible text.") {
				t.Errorf("output = %q, want the finished page", got)
			}
		})
	}
}

func startStubbornBrowser(t *testing.T) *pobearRun {
	t.Helper()
	bin := clitest.Build(t)
	dir := t.TempDir()
	started := filepath.Join(dir, "started")
	manifest := fmt.Sprintf("name: stubborn\ncommand: [sh, -c, 'touch %s; exec sleep 5']\n", started)
	if err := os.WriteFile(filepath.Join(dir, "stubborn.yaml"), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	r := startPobear(t, bin, dir, "scrape", "http://127.0.0.1:1/", "--browser", "stubborn")
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if _, err := os.Stat(started); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the adapter never started")
		}
	}
	return r
}

func TestSecondInterruptQuitsAtOnce(t *testing.T) {
	r := startStubbornBrowser(t)

	r.signal(t, syscall.SIGINT)
	time.Sleep(500 * time.Millisecond)
	r.signal(t, syscall.SIGINT)
	begin := time.Now()
	state := r.wait(t)

	if ws, ok := state.Sys().(syscall.WaitStatus); !ok || !ws.Signaled() || ws.Signal() != syscall.SIGINT {
		t.Errorf("exit %v, want pobear killed by the second SIGINT", state)
	}
	if took := time.Since(begin); took > 2*time.Second {
		t.Errorf("quitting took %v after the second signal", took)
	}
}

func TestOtherStopSignalsWhileStopping(t *testing.T) {
	r := startStubbornBrowser(t)

	r.signal(t, syscall.SIGINT)
	for _, s := range []syscall.Signal{syscall.SIGTERM, syscall.SIGHUP, syscall.SIGTERM} {
		time.Sleep(100 * time.Millisecond)
		r.signal(t, s)
	}

	if state := r.wait(t); state.ExitCode() != 130 {
		t.Errorf("exit %v, want code 130 after a clean stop", state)
	}
}

func TestInterruptBeforeTheJobStarts(t *testing.T) {
	bin := clitest.Build(t)
	r := &pobearRun{}
	stdin, feed, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer feed.Close()
	defer stdin.Close()
	r.cmd = exec.Command(bin, "run", "-") //nolint:gosec // the test's own binary
	r.cmd.Stdin, r.cmd.Stdout, r.cmd.Stderr = stdin, &r.stdout, &r.stderr
	if err := r.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(500 * time.Millisecond)
	r.signal(t, syscall.SIGTERM)
	if state := r.wait(t); state.Exited() || r.stderr.Len() != 0 {
		t.Errorf("exit %v, stderr %q; want pobear killed by the signal while it reads the spec", state, &r.stderr)
	}
}

func TestIgnoredInterruptStaysIgnored(t *testing.T) {
	bin := clitest.Build(t)
	site, stuck := stuckSite(t)
	dir := t.TempDir()
	r := startPobear(t, "/bin/sh", dir, "-c", `trap "" INT; exec "$0" "$@"`, bin, "scrape", site+"/stuck", "-t", "2s", "-r", "1")
	waitFor(t, "the stuck request", stuck)

	r.signal(t, syscall.SIGINT)

	if state := r.wait(t); state.ExitCode() != 5 || strings.Contains(r.stderr.String(), "stopping") {
		t.Errorf("exit %v, stderr %q; want the run to go on until its timeout", state, &r.stderr)
	}
}

func TestInterruptStopsMCPToolCall(t *testing.T) {
	bin := clitest.Build(t)
	site, stuck := stuckSite(t)
	stdin, feed, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer feed.Close()
	defer stdin.Close()
	r := &pobearRun{cmd: exec.Command(bin, "mcp")} //nolint:gosec // the test's own binary
	r.cmd.Stdin, r.cmd.Stdout, r.cmd.Stderr = stdin, &r.stdout, &r.stderr
	if err := r.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	fmt.Fprintln(feed, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"1"}}}`)
	fmt.Fprintln(feed, `{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	fmt.Fprintf(feed, `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"scrape","arguments":{"url":%q}}}`+"\n", site+"/stuck")
	waitFor(t, "the stuck request", stuck)

	begin := time.Now()
	r.signal(t, syscall.SIGTERM)
	state := r.wait(t)

	if state.ExitCode() != 143 || time.Since(begin) > 5*time.Second || r.stderr.Len() != 0 {
		t.Errorf("exit %v after %v, stderr %q; want 143 at once", state, time.Since(begin), &r.stderr)
	}
}
