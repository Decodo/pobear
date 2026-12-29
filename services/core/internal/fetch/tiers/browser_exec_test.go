package tiers

import (
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Decodo/pobear/pkg/fault"
	"github.com/Decodo/pobear/pkg/jobspec"
)

func TestMain(m *testing.M) {
	if os.Getenv("POBEAR_FAKE_ADAPTER") != "" {
		runFakeAdapter()
		os.Exit(0)
	}
	if addr := os.Getenv("POBEAR_FAKE_CHILD"); addr != "" {
		_, _ = net.Dial("tcp", addr) //nolint:gosec // addr is the parent test's own listener
		time.Sleep(time.Minute)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

type fakeAdapter struct {
	outMu sync.Mutex
	mu    sync.Mutex
	init  execRequest
	taken map[string]int
	urls  map[string]string
	heads map[string]map[string]string
}

func runFakeAdapter() {
	a := &fakeAdapter{taken: map[string]int{}, urls: map[string]string{}, heads: map[string]map[string]string{}}
	dec := json.NewDecoder(os.Stdin)
	for {
		var req execRequest
		if err := dec.Decode(&req); err != nil {
			if a.init.Settings["ignoreClose"] == true {
				time.Sleep(time.Minute)
			}
			return
		}
		if req.Op == "init" {
			a.init = req
			if addr, ok := req.Settings["childDials"].(string); ok {
				child := exec.Command(os.Args[0]) //nolint:gosec // the test binary itself
				child.Env = append(os.Environ(), "POBEAR_FAKE_ADAPTER=", "POBEAR_FAKE_CHILD="+addr)
				if req.Settings["childHoldsOutput"] == true {
					child.Stdout, child.Stderr = os.Stdout, os.Stderr
				}
				_ = child.Start()
			}
			if req.Settings["crash"] == true {
				fmt.Fprintln(os.Stderr, "no license for this browser")
				os.Exit(3)
			}
			if req.Settings["fail"] == true {
				a.reply(map[string]any{"id": req.ID, "error": map[string]any{"message": "no browser for " + req.Proxy}})
				continue
			}
			a.reply(map[string]any{"id": req.ID})
			continue
		}
		go a.serve(req)
	}
}

func (a *fakeAdapter) reply(v map[string]any) {
	a.outMu.Lock()
	defer a.outMu.Unlock()
	_ = json.NewEncoder(os.Stdout).Encode(v)
}

func (a *fakeAdapter) serve(req execRequest) {
	switch req.Op {
	case "open":
		u, _ := url.Parse(req.URL)
		switch u.Path {
		case "/hang":
			return
		case "/crash":
			fmt.Fprintln(os.Stderr, "ModuleNotFoundError: No module named 'browserlib' via "+a.init.Proxy)
			os.Exit(3)
		case "/print":
			a.outMu.Lock()
			fmt.Println("opening the page")
			a.outMu.Unlock()
			return
		case "/proxy-refused":
			a.reply(map[string]any{"id": req.ID, "error": map[string]any{"kind": "auth", "message": "proxy refused the login"}})
			return
		case "/no-page-id":
			a.reply(map[string]any{"id": req.ID, "status": 200})
			return
		case "/no-url":
			a.reply(map[string]any{"id": req.ID, "page": "p1", "status": 200, "html": "<html></html>"})
			return
		case "/slow":
			time.Sleep(300 * time.Millisecond)
		}
		a.mu.Lock()
		id := "p" + strconv.Itoa(len(a.urls)+1)
		a.urls[id] = req.URL
		a.heads[id] = req.Headers
		a.mu.Unlock()
		a.snapshot(req.ID, id)
	case "snapshot":
		a.snapshot(req.ID, req.Page)
	case "close":
		a.mu.Lock()
		delete(a.taken, req.Page)
		a.mu.Unlock()
		a.reply(map[string]any{"id": req.ID})
	}
}

func (a *fakeAdapter) snapshot(reqID int, page string) {
	a.mu.Lock()
	a.taken[page]++
	taken, open, pageURL, headers := a.taken[page], len(a.taken), a.urls[page], a.heads[page]
	a.mu.Unlock()
	if strings.HasSuffix(pageURL, "/challenge") && taken < 3 {
		a.reply(map[string]any{"id": reqID, "page": page, "status": 403, "url": pageURL,
			"headers": map[string]string{"cf-mitigated": "challenge"}, "html": "<html><body>Just a moment...</body></html>"})
		return
	}
	html := fmt.Sprintf("<html><body><p>Article at %s with proxy [%s], settings %v, headers %v, open pages [%d]. %s</p></body></html>",
		pageURL, a.init.Proxy, a.init.Settings, headers, open, strings.Repeat("lorem ipsum ", 10))
	a.reply(map[string]any{"id": reqID, "page": page, "status": 200, "url": pageURL,
		"headers": map[string]string{"content-type": "text/html", "set-cookie": "a=1\nb=2"}, "html": html})
}

func newFakeExecBrowser(t *testing.T, d *ExecDriver) *Browser {
	t.Helper()
	d.Command = []string{os.Args[0]}
	d.Env = map[string]string{"POBEAR_FAKE_ADAPTER": "1"}
	b := NewBrowser(d, 0)
	t.Cleanup(func() { _ = b.Close() })
	return b
}

func TestExecDriverFetch(t *testing.T) {
	t.Parallel()
	const password = "s3cret"
	const proxy = "http://bench:" + password + "@proxy.test:1"
	tests := []struct {
		name     string
		path     string
		timeout  string
		settings map[string]any
		wantKind fault.Kind
		wantBody string
		wantErr  string
	}{
		{name: "page", path: "/article", settings: map[string]any{"os": "macos"}, wantBody: "with proxy [" + proxy + "], settings map[os:macos], headers map[X-Token:abc]"},
		{name: "challenge clears on the third snapshot", path: "/challenge", wantBody: "Article at"},
		{name: "adapter error keeps its kind", path: "/proxy-refused", wantKind: fault.Auth, wantErr: "proxy refused the login"},
		{name: "adapter never answers", path: "/hang", timeout: "300ms", wantKind: fault.Timeout},
		{name: "crash shows its stderr", path: "/crash", wantKind: fault.Network, wantErr: "No module named 'browserlib' via http://***@proxy.test:1"},
		{name: "print on stdout", path: "/print", wantKind: fault.Network, wantErr: `"opening the page"; stdout is only for replies`},
		{name: "reply without a page id", path: "/no-page-id", wantKind: fault.Network, wantErr: "no page id"},
		{name: "reply without the page's url", path: "/no-url", wantKind: fault.Network, wantErr: "the page's state has no url"},
		{name: "init fails", path: "/article", settings: map[string]any{"fail": true}, wantKind: fault.Network, wantErr: "no browser for http://***@proxy.test:1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			b := newFakeExecBrowser(t, &ExecDriver{Proxy: proxy, Settings: tt.settings})
			timeout := tt.timeout
			if timeout == "" {
				timeout = "20s"
			}

			result, kind, err := b.Fetch(t.Context(), jobspec.Fetch{Timeout: timeout, Headers: map[string]string{"X-Token": "abc"}}, "https://example.test"+tt.path)

			if kind != tt.wantKind {
				t.Fatalf("kind %q (err %v), want %q", kind, err, tt.wantKind)
			}
			if tt.wantKind == "" {
				if !strings.Contains(string(result.Body), tt.wantBody) {
					t.Errorf("body %q, want it to contain %q", result.Body, tt.wantBody)
				}
				return
			}
			if !strings.Contains(err.Error(), tt.wantErr) || strings.Contains(err.Error(), password) {
				t.Errorf("err %q, want one with %q and no password", err, tt.wantErr)
			}
		})
	}
}

func TestExecDriverMatchesRepliesToPages(t *testing.T) {
	t.Parallel()
	b := newFakeExecBrowser(t, &ExecDriver{})
	var wg sync.WaitGroup
	for _, path := range []string{"/slow", "/a", "/b", "/slow?2"} {
		wg.Go(func() {
			result, kind, err := b.Fetch(t.Context(), jobspec.Fetch{Timeout: "20s"}, "https://example.test"+path)
			if err != nil || kind != "" {
				t.Errorf("%s: kind %q, err %v", path, kind, err)
				return
			}
			if !strings.Contains(string(result.Body), "Article at https://example.test"+path+" ") {
				t.Errorf("%s got body %q", path, result.Body)
			}
		})
	}
	wg.Wait()
}

func TestExecDriverClosesAPageThatOpensTooLate(t *testing.T) {
	t.Parallel()
	b := newFakeExecBrowser(t, &ExecDriver{})
	if _, kind, err := b.Fetch(t.Context(), jobspec.Fetch{Timeout: "100ms"}, "https://example.test/slow"); kind != fault.Timeout {
		t.Fatalf("kind %q, err %v, want a timeout", kind, err)
	}
	time.Sleep(500 * time.Millisecond)

	result, kind, err := b.Fetch(t.Context(), jobspec.Fetch{Timeout: "20s"}, "https://example.test/article")

	if err != nil || kind != "" {
		t.Fatalf("kind %q, err %v", kind, err)
	}
	if !strings.Contains(string(result.Body), "open pages [1]") {
		t.Errorf("the late page is still open: %s", result.Body)
	}
}

func TestExecDriverCloseLeavesNoProcesses(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name        string
		ignoreClose bool
	}{
		{name: "adapter exits but leaves a child"},
		{name: "adapter ignores its closed stdin", ignoreClose: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			listener, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer listener.Close()
			d := &ExecDriver{Settings: map[string]any{"childDials": listener.Addr().String(), "ignoreClose": tt.ignoreClose}}
			b := newFakeExecBrowser(t, d)
			if err := d.Start(t.Context()); err != nil {
				t.Fatal(err)
			}
			child, err := listener.Accept()
			if err != nil {
				t.Fatal(err)
			}
			defer child.Close()

			start := time.Now()
			_ = b.Close()

			if elapsed := time.Since(start); elapsed > 2*execCloseGrace {
				t.Errorf("Close took %s", elapsed)
			}
			select {
			case <-d.done:
			default:
				t.Error("the adapter is still running")
			}
			_ = child.SetReadDeadline(time.Now().Add(5 * time.Second))
			if _, err := child.Read(make([]byte, 1)); err == nil || os.IsTimeout(err) {
				t.Errorf("the adapter's child is still running (read: %v)", err)
			}
		})
	}
}

func TestExecDriverNoticesACrashWhileItsChildLives(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		crash   bool
		path    string
		wantErr string
	}{
		{name: "while starting", crash: true, wantErr: "exited (exit status 3); its last output: no license for this browser"},
		{name: "while opening a page", path: "/crash", wantErr: "exited (exit status 3); its last output: ModuleNotFoundError"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			listener, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer listener.Close()
			b := newFakeExecBrowser(t, &ExecDriver{Settings: map[string]any{
				"childDials": listener.Addr().String(), "childHoldsOutput": true, "crash": tt.crash,
			}})

			start := time.Now()
			_, kind, err := b.Fetch(t.Context(), jobspec.Fetch{Timeout: "20s"}, "https://example.test"+tt.path)

			if kind != fault.Network || err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("kind %q, err %v, want one with %q", kind, err, tt.wantErr)
			}
			if elapsed := time.Since(start); elapsed > 10*time.Second {
				t.Errorf("the crash was noticed after %s", elapsed)
			}
			child, err := listener.Accept()
			if err != nil {
				t.Fatal(err)
			}
			defer child.Close()
			_ = child.SetReadDeadline(time.Now().Add(5 * time.Second))
			if _, err := child.Read(make([]byte, 1)); err == nil || os.IsTimeout(err) {
				t.Errorf("the adapter's child is still running (read: %v)", err)
			}
		})
	}
}

func TestExecDriverFindCommand(t *testing.T) {
	script := fakeBrowserScript(t, "exit 0")
	dir, file := filepath.Split(script)
	if err := os.WriteFile(filepath.Join(dir, "notes.txt"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		command string
		want    string
		wantErr string
	}{
		{command: "./" + file, want: script},
		{command: script, want: script},
		{command: "./missing", wantErr: "not found; check `command:`"},
		{command: "pobear-no-such-command", wantErr: `command "pobear-no-such-command" not found`},
		{command: "./notes.txt", wantErr: "is not an executable file"},
	}
	for _, tt := range tests {
		t.Run(tt.command, func(t *testing.T) {
			d := &ExecDriver{Command: []string{tt.command}, Dir: dir}

			got, err := d.findCommand()

			if got != tt.want || (err != nil) != (tt.wantErr != "") {
				t.Fatalf("got %q, err %v, want %q", got, err, tt.want)
			}
			if err != nil && !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("err %q, want one with %q", err, tt.wantErr)
			}
		})
	}
}

func TestExecDriverSplitsRepeatedHeaders(t *testing.T) {
	r := execReply{Headers: map[string]string{"set-cookie": "a=1\nb=2"}}

	if got := r.snapshot().Header.Values("Set-Cookie"); len(got) != 2 || got[0] != "a=1" || got[1] != "b=2" {
		t.Errorf("Set-Cookie %q, want two values", got)
	}
}
