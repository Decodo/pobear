package tiers

import (
	"cmp"
	"compress/gzip"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/cdproto/page"

	"github.com/Decodo/pobear/pkg/fault"
	"github.com/Decodo/pobear/pkg/jobspec"
)

var filler = strings.Repeat("lorem ipsum ", 10)

func startTestBrowser(t *testing.T, d *CDPDriver) *Browser {
	t.Helper()
	if testing.Short() {
		t.Skip("starts Chrome")
	}
	b := &Browser{Driver: d}
	t.Cleanup(func() { _ = b.Close() })
	if err := d.Start(t.Context()); err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			t.Skip("no Chrome installed")
		}
		t.Fatalf("start Chrome: %v", err)
	}
	return b
}

func browserTestSite(t *testing.T) *httptest.Server {
	t.Helper()
	release := make(chan struct{})
	mux := http.NewServeMux()
	html := func(path, body string) {
		mux.HandleFunc(path, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			fmt.Fprint(w, "<!doctype html><html><body>"+body+"</body></html>")
		})
	}
	html("/js", `<div id="app"></div><script>document.getElementById("app").textContent = "Rendered by " + "JavaScript: `+filler+`";</script>`)
	html("/redirect-js", `<script>location.replace("/js")</script>`)
	html("/late", `<div id="app">Loading</div><script>setTimeout(() => {
document.getElementById("app").innerHTML = "<b class='price'>19.99</b> `+filler+`";
}, 3000)</script>`)
	html("/hang", `<p>Visible before load. `+filler+`</p><img src="/hang.png">`)
	html("/tab/{n}", `<p id="out"></p><script>
fetch("/data" + location.pathname).then(r => r.text()).then(s => { document.getElementById("out").textContent = s + " `+filler+`"; });
</script>`)
	mux.HandleFunc("/data/tab/{n}", func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(200 * time.Millisecond)
		n, _ := strconv.Atoi(r.PathValue("n"))
		fmt.Fprintf(w, "content of tab [%d]", n)
	})
	html("/slow-api", `<p>`+filler+`</p><p id="out"></p><script>
fetch("/data/slow").then(r => r.text()).then(s => { document.getElementById("out").textContent = s; });
</script>`)
	mux.HandleFunc("/data/slow", func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(1500 * time.Millisecond)
		fmt.Fprint(w, "slow answer")
	})
	html("/polls", `<p>Polling page. `+filler+`</p><script>setInterval(() => fetch("/data/tab/1"), 300)</script>`)
	mux.HandleFunc("/vendor-cookie", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Set-Cookie", "_abck=x; Path=/")
		w.WriteHeader(http.StatusMethodNotAllowed)
		fmt.Fprint(w, "<html><body>Not allowed</body></html>")
	})
	mux.HandleFunc("/login", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("WWW-Authenticate", `Basic realm="site"`)
		w.WriteHeader(http.StatusUnauthorized)
	})
	mux.HandleFunc("/redirect-to-denied", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Set-Cookie", "hop=1")
		http.Redirect(w, r, "/denied", http.StatusFound)
	})
	mux.HandleFunc("/hang.png", func(http.ResponseWriter, *http.Request) { <-release })
	mux.HandleFunc("/denied", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Add("Set-Cookie", "a=1")
		w.Header().Add("Set-Cookie", "b=2")
		w.WriteHeader(http.StatusForbidden)
		fmt.Fprint(w, "<html><body>Access denied</body></html>")
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(func() {
		close(release)
		srv.Close()
	})
	return srv
}

func TestCDPDriverFetch(t *testing.T) {
	site := browserTestSite(t)
	b := startTestBrowser(t, &CDPDriver{})
	closedPort := httptest.NewServer(http.NotFoundHandler())
	closedPort.Close()

	tests := []struct {
		name       string
		url        string
		expect     string
		timeout    string
		wantKind   fault.Kind
		wantReason string
		wantStatus int
		wantURL    string
		wantBody   string
	}{
		{name: "renders JavaScript", url: site.URL + "/js", wantStatus: 200, wantURL: site.URL + "/js", wantBody: "Rendered by JavaScript"},
		{name: "follows a JavaScript redirect", url: site.URL + "/redirect-js", wantStatus: 200, wantURL: site.URL + "/js", wantBody: "Rendered by JavaScript"},
		{name: "waits for the expected element", url: site.URL + "/late", expect: ".price", wantStatus: 200, wantURL: site.URL + "/late", wantBody: "19.99"},
		{name: "waits for a near-empty page", url: site.URL + "/late", wantStatus: 200, wantURL: site.URL + "/late", wantBody: "19.99"},
		{name: "expected element never appears", url: site.URL + "/js", expect: ".price", timeout: "4s", wantKind: fault.Blocked, wantReason: "expect", wantStatus: 200, wantURL: site.URL + "/js", wantBody: "Rendered by JavaScript"},
		{name: "takes the page when load never finishes", url: site.URL + "/hang", timeout: "6s", wantStatus: 200, wantURL: site.URL + "/hang", wantBody: "Visible before load"},
		{name: "waits for a slow API", url: site.URL + "/slow-api", wantStatus: 200, wantURL: site.URL + "/slow-api", wantBody: "slow answer"},
		{name: "busy page with a short timeout", url: site.URL + "/polls", timeout: "2500ms", wantStatus: 200, wantURL: site.URL + "/polls", wantBody: "Polling page"},
		{name: "blocked status", url: site.URL + "/denied", wantKind: fault.Blocked, wantReason: "status-403", wantStatus: 403, wantURL: site.URL + "/denied", wantBody: "Access denied"},
		{name: "vendor cookie is seen", url: site.URL + "/vendor-cookie", wantKind: fault.Blocked, wantReason: "vendor-cookie:akamai", wantStatus: 405, wantURL: site.URL + "/vendor-cookie", wantBody: "Not allowed"},
		{name: "refused connection", url: closedPort.URL, wantKind: fault.Network},
		{name: "site login", url: site.URL + "/login", wantKind: fault.Auth},
		{name: "timeout", url: site.URL + "/hang.png", timeout: "1s", wantKind: fault.Timeout},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			timeout := tt.timeout
			if timeout == "" {
				timeout = "20s"
			}

			result, kind, err := b.Fetch(t.Context(), jobspec.Fetch{Timeout: timeout, Expect: tt.expect}, tt.url)

			if kind != tt.wantKind {
				t.Fatalf("kind %q (err %v), want %q", kind, err, tt.wantKind)
			}
			if tt.wantStatus == 0 {
				if result != nil {
					t.Errorf("result %+v, want none", result)
				}
				return
			}
			if result.Status != tt.wantStatus || result.FinalURL != tt.wantURL || result.Reason != tt.wantReason {
				t.Errorf("got status %d, url %q, reason %q; want %d, %q, %q", result.Status, result.FinalURL, result.Reason, tt.wantStatus, tt.wantURL, tt.wantReason)
			}
			if !strings.Contains(string(result.Body), tt.wantBody) {
				t.Errorf("body has no %q:\n%s", tt.wantBody, result.Body)
			}
		})
	}

	t.Run("tabs load at once and keep their own pages", func(t *testing.T) {
		t.Parallel()
		var wg sync.WaitGroup
		for n := range 8 {
			wg.Go(func() {
				url := fmt.Sprintf("%s/tab/%d", site.URL, n)
				result, kind, err := b.Fetch(t.Context(), jobspec.Fetch{Timeout: "20s"}, url)
				if err != nil || kind != "" {
					t.Errorf("tab %d: kind %q, err %v", n, kind, err)
					return
				}
				if want := fmt.Sprintf("content of tab [%d]", n); !strings.Contains(string(result.Body), want) || result.FinalURL != url {
					t.Errorf("tab %d: url %q, body has no %q:\n%s", n, result.FinalURL, want, result.Body)
				}
			})
		}
		wg.Wait()
	})

	t.Run("cookies come from the final response, one value each", func(t *testing.T) {
		t.Parallel()
		p, err := b.Driver.Open(t.Context(), PageRequest{URL: site.URL + "/redirect-to-denied"})
		if err != nil {
			t.Fatal(err)
		}
		defer p.Close()
		snap, err := p.Snapshot(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if got, want := snap.Header.Values("Set-Cookie"), []string{"a=1", "b=2"}; !slices.Equal(got, want) {
			t.Errorf("Set-Cookie %q, want %q", got, want)
		}
	})
}

func TestCDPDriverDialogs(t *testing.T) {
	show := `document.body.append("answer: " + answer + ". ` + filler + `")`
	pages := map[string]string{
		"/alert":        `<script>const answer = alert("hi"); ` + show + `</script>`,
		"/confirm":      `<script>const answer = confirm("sure?"); ` + show + `</script>`,
		"/prompt":       `<script>const answer = prompt("name?", "x"); ` + show + `</script>`,
		"/several":      `<script>alert(1); alert(2); const answer = confirm("sure?"); ` + show + `</script>`,
		"/after-load":   `<script>onload = () => setTimeout(() => { const answer = alert("hi"); ` + show + ` }, 100)</script>`,
		"/in-a-frame":   `<iframe src="/alert"></iframe><script>const answer = "parent"; ` + show + `</script>`,
		"/then-replace": `<script>alert("moving"); location.replace("/confirm")</script>`,
	}
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, "<!doctype html><html><body>"+pages[r.URL.Path]+"</body></html>")
	}))
	t.Cleanup(site.Close)
	b := startTestBrowser(t, &CDPDriver{})

	for path, want := range map[string]string{
		"/alert":        "answer: undefined.",
		"/confirm":      "answer: false.",
		"/prompt":       "answer: null.",
		"/several":      "answer: false.",
		"/after-load":   "answer: undefined.",
		"/in-a-frame":   "answer: parent.",
		"/then-replace": "answer: false.",
	} {
		t.Run(path, func(t *testing.T) {
			t.Parallel()
			result, kind, err := b.Fetch(t.Context(), jobspec.Fetch{Timeout: "10s"}, site.URL+path)
			if err != nil || kind != "" {
				t.Fatalf("kind %q, err %v", kind, err)
			}
			if !strings.Contains(string(result.Body), want) {
				t.Errorf("body has no %q:\n%s", want, result.Body)
			}
		})
	}
}

func TestCDPDriverFiles(t *testing.T) {
	t.Parallel()
	const pdf = "%PDF-1.4\n\x9c\xff\x00\n%%EOF"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		send := func(status int, contentType, body string) {
			w.Header().Set("Content-Type", contentType)
			w.WriteHeader(status)
			_, _ = io.WriteString(w, body)
		}
		switch r.URL.Path {
		case "/pdf":
			send(200, "application/pdf; qs=0.001", pdf)
		case "/json":
			send(200, "application/json", `{"a": "<b>"}`)
		case "/latin1":
			send(200, "text/plain; charset=iso-8859-1", "caf\xe9")
		case "/zip":
			send(200, "application/zip", "PK\x03\x04\xff")
		case "/gzip":
			w.Header().Set("Content-Encoding", "gzip")
			w.Header().Set("Content-Type", "application/json")
			gz := gzip.NewWriter(w)
			_, _ = io.WriteString(gz, `{"zipped": true}`)
			_ = gz.Close()
		case "/download":
			w.Header().Set("Content-Disposition", `attachment; filename=a b.html`)
			send(200, "text/html", "<p>saved page</p>")
		case "/missing":
			send(404, "application/json", `{"error": "missing"}`)
		case "/redirect":
			http.Redirect(w, r, "/json", http.StatusFound)
		case "/slow":
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"slow":`)
			_ = http.NewResponseController(w).Flush()
			time.Sleep(1500 * time.Millisecond)
			_, _ = io.WriteString(w, `true}`)
		case "/cut":
			w.Header().Set("Content-Length", "100")
			send(200, "application/json", `{"cut":`)
		case "/then-json":
			send(200, "text/html", `<p>Moving</p><script>location.replace("/json")</script>`)
		case "/then-download":
			send(200, "text/html", `<p>Your download starts soon. `+filler+`</p><script>location.href = "/zip"</script>`)
		case "/frame":
			send(200, "text/html", `<p>Page with a frame. `+filler+`</p><iframe src="/json"></iframe>`)
		default:
			send(200, "text/html", "<p>Ordinary page. "+filler+"</p>")
		}
	}))
	t.Cleanup(srv.Close)
	b := startTestBrowser(t, &CDPDriver{})

	tests := []struct {
		path       string
		expect     string
		wantBody   string
		wantPart   string
		wantURL    string
		wantStatus int
		wantKind   fault.Kind
	}{
		{path: "/pdf", wantBody: pdf},
		{path: "/json", wantBody: `{"a": "<b>"}`},
		{path: "/latin1", wantBody: "café"},
		{path: "/zip", wantBody: "PK\x03\x04\xff"},
		{path: "/gzip", wantBody: `{"zipped": true}`},
		{path: "/download", wantPart: "<p>saved page</p>", wantKind: fault.Blocked},
		{path: "/missing", wantBody: `{"error": "missing"}`, wantStatus: 404, wantKind: fault.HTTP},
		{path: "/redirect", wantBody: `{"a": "<b>"}`, wantURL: "/json"},
		{path: "/slow", wantBody: `{"slow":true}`},
		{path: "/cut", wantKind: fault.Network},
		{path: "/then-json", wantBody: `{"a": "<b>"}`, wantURL: "/json"},
		{path: "/then-download", wantPart: "Your download starts soon."},
		{path: "/frame", wantPart: "Page with a frame."},
		{path: "/page", wantPart: "Ordinary page."},
		{path: "/json?expect", expect: "h1", wantBody: `{"a": "<b>"}`, wantKind: fault.Blocked},
	}
	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			t.Parallel()
			start := time.Now()
			result, kind, err := b.Fetch(t.Context(), jobspec.Fetch{Timeout: "20s", Expect: tt.expect}, srv.URL+tt.path)

			if kind != tt.wantKind {
				t.Fatalf("kind %q (err %v), want %q", kind, err, tt.wantKind)
			}
			if elapsed := time.Since(start); elapsed > 15*time.Second {
				t.Errorf("took %s", elapsed)
			}
			if tt.wantBody == "" && tt.wantPart == "" {
				return
			}
			if body := string(result.Body); (tt.wantBody != "" && body != tt.wantBody) || !strings.Contains(body, tt.wantPart) {
				t.Errorf("body %q, want %q", body, tt.wantBody+tt.wantPart)
			}
			if want := srv.URL + cmp.Or(tt.wantURL, tt.path); result.FinalURL != want {
				t.Errorf("final URL %q, want %q", result.FinalURL, want)
			}
			if want := cmp.Or(tt.wantStatus, 200); result.Status != want {
				t.Errorf("status %d, want %d", result.Status, want)
			}
		})
	}
}

func TestCDPDriverSavesNoDownloads(t *testing.T) {
	t.Parallel()
	served := make(chan struct{}, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/zip")
		_, _ = io.WriteString(w, "PK\x03\x04")
		served <- struct{}{}
	}))
	t.Cleanup(srv.Close)
	home := t.TempDir()
	downloads := filepath.Join(home, "Downloads")
	if err := os.Mkdir(downloads, 0o750); err != nil {
		t.Fatal(err)
	}
	b := startTestBrowser(t, &CDPDriver{
		Args: []string{"--use-mock-keychain"},
		Env:  map[string]string{"HOME": home, "CFFIXED_USER_HOME": home},
	})

	if _, _, err := b.Fetch(t.Context(), jobspec.Fetch{Timeout: "20s"}, srv.URL+"/saved.zip"); err != nil {
		t.Fatal(err)
	}

	<-served
	time.Sleep(time.Second)
	files, err := os.ReadDir(downloads)
	if err != nil || len(files) > 0 {
		t.Errorf("the browser saved %v (err %v)", files, err)
	}
}

func TestCDPDriverShadowDOM(t *testing.T) {
	var imageLoads, built atomic.Int32
	pages := map[string]string{
		"/none": `<main><p>No components. ` + filler + `</p><slot>plain slot</slot><template><b>unused</b></template></main>`,
		"/open": `<my-app></my-app><script>
document.querySelector("my-app").attachShadow({mode: "open"}).innerHTML = "<h1>Title</h1><p>` + filler + `</p>";
</script>`,
		"/nested": `<my-app></my-app><script>
const outer = document.querySelector("my-app").attachShadow({mode: "open"});
outer.innerHTML = "<my-card></my-card><p>` + filler + `</p>";
outer.querySelector("my-card").attachShadow({mode: "open"}).innerHTML = "<h2>Inner</h2>";
</script>`,
		"/slots": `<my-card><i slot="name">Given name</i><u>Given text</u><s slot="nowhere">Not shown</s></my-card><script>
document.querySelector("my-card").attachShadow({mode: "open"}).innerHTML =
	"<h2><slot name='name'>Default name</slot></h2><p><slot></slot></p><em><slot name='more'>Default more</slot></em><p>` + filler + `</p>";
</script>`,
		"/closed": `<my-app>Outside</my-app><p>` + filler + `</p><script>
document.querySelector("my-app").attachShadow({mode: "closed"}).innerHTML = "<h1>Hidden</h1>";
</script>`,
		"/untouched": `<my-img></my-img><p>` + filler + `</p><script>
customElements.define("my-img", class extends HTMLElement {
	constructor() { super(); fetch("/built"); }
	connectedCallback() { this.attachShadow({mode: "open"}).innerHTML = "<img src='/image'>"; }
});
</script>`,
	}
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/image":
			imageLoads.Add(1)
			w.Header().Set("Cache-Control", "no-store")
		case "/built":
			built.Add(1)
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, "<!doctype html><html><head></head><body>"+pages[r.URL.Path]+"</body></html>")
	}))
	t.Cleanup(site.Close)
	b := startTestBrowser(t, &CDPDriver{})

	tests := []struct {
		path, expect string
		want         []string
		wantNot      []string
	}{
		{path: "/none", want: []string{pages["/none"]}},
		{path: "/open", expect: "my-app h1", want: []string{"<my-app><h1>Title</h1>"}},
		{path: "/nested", expect: "my-app my-card h2", want: []string{"<my-app><my-card><h2>Inner</h2></my-card>"}},
		{
			path:    "/slots",
			want:    []string{`<h2><i slot="name">Given name</i></h2><p><u>Given text</u></p><em>Default more</em>`},
			wantNot: []string{"<s slot"},
		},
		{path: "/closed", want: []string{"<my-app>Outside</my-app>"}, wantNot: []string{"<my-app><h1>"}},
		{path: "/untouched", want: []string{`<my-img><img src="/image"></my-img>`}},
	}
	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			result, kind, err := b.Fetch(t.Context(), jobspec.Fetch{Timeout: "10s", Expect: tt.expect}, site.URL+tt.path)
			if err != nil || kind != "" {
				t.Fatalf("kind %q, err %v", kind, err)
			}
			for _, want := range tt.want {
				if !strings.Contains(string(result.Body), want) {
					t.Errorf("body has no %q:\n%s", want, result.Body)
				}
			}
			for _, not := range tt.wantNot {
				if strings.Contains(string(result.Body), not) {
					t.Errorf("body has %q:\n%s", not, result.Body)
				}
			}
		})
	}
	if images, constructed := imageLoads.Load(), built.Load(); images != 1 || constructed != 1 {
		t.Errorf("image loaded %d times and component built %d times, want once each", images, constructed)
	}
}

func TestAcceptsDialog(t *testing.T) {
	for kind, want := range map[page.DialogType]bool{
		page.DialogTypeAlert:        true,
		page.DialogTypeBeforeunload: true,
		page.DialogTypeConfirm:      false,
		page.DialogTypePrompt:       false,
	} {
		if got := acceptsDialog(kind); got != want {
			t.Errorf("acceptsDialog(%q) = %v, want %v", kind, got, want)
		}
	}
}

func TestTabActivityWaitQuiet(t *testing.T) {
	const ms = time.Millisecond
	sent := func(id string, kind network.ResourceType) any {
		return &network.EventRequestWillBeSent{RequestID: network.RequestID(id), Type: kind}
	}
	finished := func(id string) any { return &network.EventLoadingFinished{RequestID: network.RequestID(id)} }
	failed := func(id string) any { return &network.EventLoadingFailed{RequestID: network.RequestID(id)} }
	type step struct {
		at time.Duration
		ev any
	}
	var polling, longPolling []step
	for i := range 100 {
		id, at := strconv.Itoa(i), time.Duration(i)*300*ms
		polling = append(polling, step{at, sent(id, network.ResourceTypeFetch)}, step{at + 50*ms, finished(id)})
		at = time.Duration(i) * 2000 * ms
		longPolling = append(longPolling, step{at, sent(id, network.ResourceTypeFetch)}, step{at + 1900*ms, finished(id)})
	}

	tests := []struct {
		name  string
		steps []step
		limit time.Duration
		want  time.Duration
	}{
		{name: "nothing pending", want: 500 * ms},
		{name: "slow answer", steps: []step{{0, sent("a", network.ResourceTypeFetch)}, {1500 * ms, finished("a")}}, want: 2000 * ms},
		{name: "answer after the settle time", steps: []step{{0, sent("a", network.ResourceTypeXHR)}, {6000 * ms, finished("a")}}, want: 6500 * ms},
		{name: "one slow answer leads to another", steps: []step{
			{0, sent("a", network.ResourceTypeXHR)}, {3000 * ms, finished("a")},
			{3050 * ms, sent("b", network.ResourceTypeXHR)}, {5000 * ms, finished("b")},
		}, want: 5500 * ms},
		{name: "slow request fails", steps: []step{{0, sent("a", network.ResourceTypeScript)}, {1000 * ms, failed("a")}}, want: 1500 * ms},
		{name: "never answered", steps: []step{{0, sent("a", network.ResourceTypeFetch)}}, want: 10 * time.Second},
		{name: "redirect keeps the first start time", steps: []step{{0, sent("a", network.ResourceTypeFetch)}, {4000 * ms, sent("a", network.ResourceTypeFetch)}}, want: 10 * time.Second},
		{name: "slow image", steps: []step{{0, sent("a", network.ResourceTypeImage)}}, want: 500 * ms},
		{name: "polling", steps: polling, want: 2500 * ms},
		{name: "long polling", steps: longPolling, want: 10 * time.Second},
		{name: "never answered, less time left", steps: []step{{0, sent("a", network.ResourceTypeFetch)}}, limit: 3000 * ms, want: 3000 * ms},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				limit := tt.limit
				if limit == 0 {
					limit = browserAnswerCap
				}
				activity := newTabActivity()
				for _, s := range tt.steps {
					time.AfterFunc(s.at, func() { activity.observe(s.ev) })
				}
				synctest.Wait()

				start := time.Now()
				activity.waitQuiet(t.Context(), limit)

				if got := time.Since(start); got < tt.want || got > tt.want+browserPoll {
					t.Errorf("waited %v, want %v", got, tt.want)
				}
			})
		})
	}

	t.Run("an unanswered request is waited for only once", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			activity := newTabActivity()
			activity.observe(sent("a", network.ResourceTypeFetch))
			activity.waitQuiet(t.Context(), browserAnswerCap)

			start := time.Now()
			activity.waitQuiet(t.Context(), browserAnswerCap)

			if got := time.Since(start); got != 0 {
				t.Errorf("waited %v again, want no wait", got)
			}
		})
	})
}

func loginProxy(t *testing.T, siteAuth *atomic.Value) (host string) {
	t.Helper()
	want := "Basic " + base64.StdEncoding.EncodeToString([]byte("bench:s3cret"))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Header.Get("Proxy-Authorization") != want:
			w.Header().Set("Proxy-Authenticate", `Basic realm="proxy"`)
			w.WriteHeader(http.StatusProxyAuthRequired)
		case r.Method == http.MethodConnect:
			tunnel(w, r.Host)
		case r.URL.Path == "/login":
			if got := r.Header.Get("Authorization"); got != "" {
				siteAuth.Store(got)
			}
			w.Header().Set("WWW-Authenticate", `Basic realm="site"`)
			w.WriteHeader(http.StatusUnauthorized)
			fmt.Fprint(w, "<html><body>Log in first</body></html>")
		default:
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			fmt.Fprint(w, "<html><body><p>Served via the proxy. "+filler+"</p></body></html>")
		}
	}))
	t.Cleanup(srv.Close)
	return strings.TrimPrefix(srv.URL, "http://")
}

func tunnel(w http.ResponseWriter, host string) {
	upstream, err := net.Dial("tcp", host) //nolint:gosec // host is this test's own server
	if err != nil {
		w.WriteHeader(http.StatusBadGateway)
		return
	}
	w.WriteHeader(http.StatusOK)
	conn, buf, err := http.NewResponseController(w).Hijack()
	if err != nil {
		_ = upstream.Close()
		return
	}
	go func() {
		_, _ = io.Copy(upstream, buf)
		_ = upstream.Close()
	}()
	_, _ = io.Copy(conn, upstream)
	_ = conn.Close()
}

func TestCDPDriverProxyLogin(t *testing.T) {
	t.Parallel()
	var siteAuth atomic.Value
	proxy := loginProxy(t, &siteAuth)
	secure := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, "<html><body><p>Served over TLS. "+filler+"</p></body></html>")
	}))
	t.Cleanup(secure.Close)

	tests := []struct {
		name     string
		login    string
		url      string
		wantKind fault.Kind
		wantErr  string
		wantBody string
	}{
		{name: "http page", login: "bench:s3cret@", url: "http://pobear-browser.test/page", wantBody: "Served via the proxy"},
		{name: "https page", login: "bench:s3cret@", url: secure.URL, wantBody: "Served over TLS"},
		{name: "wrong password, http page", login: "bench:wrong@", url: "http://pobear-browser.test/page", wantKind: fault.Auth, wantErr: "rejected its username or password"},
		{name: "wrong password, https page", login: "bench:wrong@", url: secure.URL, wantKind: fault.Auth, wantErr: "rejected its username or password"},
		{name: "no password, http page", url: "http://pobear-browser.test/page", wantKind: fault.Auth, wantErr: "the proxy or the site asks for a username"},
		{name: "no password, https page", url: secure.URL, wantKind: fault.Auth, wantErr: "the proxy or the site asks for a username"},
		{name: "the site's own login never gets the proxy password", login: "bench:s3cret@", url: "http://pobear-browser.test/login", wantKind: fault.Auth, wantErr: "401"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := startTestBrowser(t, &CDPDriver{Proxy: "http://" + tt.login + proxy, Args: []string{"--ignore-certificate-errors"}})

			result, kind, err := b.Fetch(t.Context(), jobspec.Fetch{Timeout: "15s"}, tt.url)

			if kind != tt.wantKind {
				t.Fatalf("kind %q (err %v), want %q", kind, err, tt.wantKind)
			}
			if tt.wantKind != "" {
				if !strings.Contains(err.Error(), tt.wantErr) || strings.Contains(err.Error(), "bench") {
					t.Errorf("err %q, want one with %q and no credentials", err, tt.wantErr)
				}
				return
			}
			if !strings.Contains(string(result.Body), tt.wantBody) {
				t.Errorf("body has no %q:\n%s", tt.wantBody, result.Body)
			}
		})
	}
	if got := siteAuth.Load(); got != nil {
		t.Errorf("the site received Authorization %q", got)
	}
}

func TestChromeProxy(t *testing.T) {
	tests := []struct {
		raw        string
		wantServer string
		wantUser   string
		wantErr    string
	}{
		{raw: "http://u@proxy.test:1", wantServer: "http://proxy.test:1", wantUser: "u"},
		{raw: "https://proxy.test:1", wantServer: "https://proxy.test:1"},
		{raw: "socks5://proxy.test:1", wantServer: "socks5://proxy.test:1"},
		{raw: "socks5h://proxy.test:1", wantServer: "socks5://proxy.test:1"},
		{raw: "socks5h://u:s3cret@proxy.test:1", wantErr: "can't log in to a SOCKS proxy"},
		{raw: "http://u:s3cret@proxy.test:bad", wantErr: "invalid port"},
	}
	for _, tt := range tests {
		t.Run(tt.raw, func(t *testing.T) {
			server, user, err := chromeProxy(tt.raw)

			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) || strings.Contains(err.Error(), "s3cret") {
					t.Fatalf("err %v, want one with %q and no password", err, tt.wantErr)
				}
				return
			}
			if err != nil || server != tt.wantServer || user.Username() != tt.wantUser {
				t.Errorf("got %q, user %q, err %v", server, user.Username(), err)
			}
		})
	}
}

func TestCDPDriverReplacesUserAgent(t *testing.T) {
	t.Parallel()
	var sent atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			sent.Store(r.UserAgent())
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, `<html><body><p id="out"></p><script>
navigator.userAgentData.getHighEntropyValues(["architecture", "fullVersionList"]).then(h => {
  document.getElementById("out").textContent = "ua=" + navigator.userAgent + " arch=[" + h.architecture + "] versions=" + h.fullVersionList.length + " `+filler+`";
});
</script></body></html>`)
	}))
	defer srv.Close()
	b := startTestBrowser(t, &CDPDriver{UserAgentReplace: map[string]string{"HeadlessChrome/": "Chrome/"}})

	result, kind, err := b.Fetch(t.Context(), jobspec.Fetch{Timeout: "15s"}, srv.URL)

	if err != nil || kind != "" {
		t.Fatalf("Fetch: kind %q, err %v", kind, err)
	}
	ua, _ := sent.Load().(string)
	if strings.Contains(ua, "Headless") || !strings.Contains(ua, " Chrome/") {
		t.Errorf("User-Agent header %q not replaced", ua)
	}
	body := string(result.Body)
	if !strings.Contains(body, "ua="+ua+" ") {
		t.Errorf("navigator.userAgent differs from the header %q:\n%s", ua, body)
	}
	if strings.Contains(body, "arch=[]") || strings.Contains(body, "versions=0") {
		t.Errorf("client hints are blank:\n%s", body)
	}
}

func TestCDPDriverAppliesManifestArgs(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, `<html><body><p id="out"></p><script>
document.getElementById("out").textContent = "screen=" + screen.width + "x" + screen.height + " webdriver=" + navigator.webdriver + " `+filler+`";
</script></body></html>`)
	}))
	defer srv.Close()
	b := startTestBrowser(t, &CDPDriver{Args: []string{
		"--disable-blink-features=AutomationControlled",
		"--screen-info={0,0 1920x1080 workAreaTop=25 devicePixelRatio=1 colorDepth=24}",
	}})

	result, kind, err := b.Fetch(t.Context(), jobspec.Fetch{Timeout: "20s"}, srv.URL)

	if err != nil || kind != "" {
		t.Fatalf("Fetch: kind %q, err %v", kind, err)
	}
	if want := "screen=1920x1080 webdriver=false"; !strings.Contains(string(result.Body), want) {
		t.Errorf("body has no %q:\n%s", want, result.Body)
	}
}

func fakeBrowserScript(t *testing.T, script string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("needs a shell script")
	}
	path := filepath.Join(t.TempDir(), "browser")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+script+"\n"), 0o700); err != nil { //nolint:gosec // the script has to be executable, and it lives in t.TempDir()
		t.Fatal(err)
	}
	return path
}

func TestCDPDriverRejectsFirefox(t *testing.T) {
	t.Parallel()
	d := &CDPDriver{Executable: fakeBrowserScript(t, "echo 'Mozilla Firefox 162.0.2'")}
	defer d.Close()

	err := d.Start(t.Context())

	if err == nil || !strings.Contains(err.Error(), "Firefox-based") || !strings.Contains(err.Error(), "`command:`") {
		t.Fatalf("err %v, want a Firefox error pointing to `command:`", err)
	}
}

func TestCDPDriverSlowStartCanBeInterrupted(t *testing.T) {
	t.Parallel()
	d := &CDPDriver{Executable: fakeBrowserScript(t, `[ "$1" = --version ] && exit 0; exec sleep 30`)}
	b := &Browser{Driver: d}
	start := time.Now()
	ctx, cancel := context.WithCancel(t.Context())
	time.AfterFunc(500*time.Millisecond, cancel)

	_, _, err := b.Fetch(ctx, jobspec.Fetch{Timeout: "20s"}, "https://example.test/")
	_ = b.Close()

	if !errors.Is(err, context.Canceled) {
		t.Errorf("err %v, want canceled", err)
	}
	if elapsed := time.Since(start); elapsed > 10*time.Second {
		t.Errorf("fetch and close took %s", elapsed)
	}
}

func TestCDPDriverStartAfterClose(t *testing.T) {
	d := &CDPDriver{}
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}

	if err := d.Start(t.Context()); !errors.Is(err, errDriverClosed) {
		t.Fatalf("err %v, want %v", err, errDriverClosed)
	}
}

type requestLog struct {
	mu   sync.Mutex
	seen map[string]http.Header
}

func (l *requestLog) header(target string) (http.Header, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	h, ok := l.seen[target]
	return h, ok
}

func multiHostSite(t *testing.T) (port string, log *requestLog) {
	t.Helper()
	log = &requestLog{seen: map[string]http.Header{}}
	srv := httptest.NewUnstartedServer(nil)
	_, port, _ = net.SplitHostPort(srv.Listener.Addr().String())
	srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, _ := net.SplitHostPort(r.Host)
		log.mu.Lock()
		log.seen[host+r.URL.RequestURI()] = r.Header.Clone()
		log.mu.Unlock()
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		switch r.URL.Path {
		case "/assets":
			fmt.Fprintf(w, `<html><body><p>%s</p><img src="http://site.test:%[2]s/own.png"><img src="http://api.site.test:%[2]s/sub.png">
<img src="http://ads.test:%[2]s/ad.png"><img src="http://notsite.test:%[2]s/suffix.png"></body></html>`, filler, port)
		case "/to-other":
			http.Redirect(w, r, "http://ads.test:"+port+"/landing", http.StatusFound)
		case "/to-www":
			http.Redirect(w, r, "http://www.site.test:"+port+"/landing", http.StatusFound)
		case "/js-to-other":
			fmt.Fprintf(w, `<html><body>Moving<script>location.replace("http://ads.test:%s/landing")</script></body></html>`, port)
		case "/item":
			if r.URL.RawQuery == "" {
				http.Redirect(w, r, "/item?private=1", http.StatusFound)
				return
			}
			fmt.Fprint(w, "<html><body><p>Private. "+filler+"</p></body></html>")
		case "/clears":
			if r.URL.RawQuery == "" {
				fmt.Fprint(w, `<html><body>Checking<script>location.replace("/clears?token=1")</script></body></html>`)
				return
			}
			fmt.Fprint(w, "<html><body><p>Cleared. "+filler+"</p></body></html>")
		case "/sets-cookies":
			w.Header().Add("Set-Cookie", "clearance=ok; Path=/")
			w.Header().Add("Set-Cookie", "lang=fr; Path=/")
			fmt.Fprint(w, `<html><body><p>`+filler+`</p><img src="/after-cookies.png"></body></html>`)
		default:
			fmt.Fprint(w, "<html><body><p>Landed. "+filler+"</p></body></html>")
		}
	})
	srv.Start()
	t.Cleanup(srv.Close)
	return port, log
}

func TestCDPDriverRequests(t *testing.T) {
	t.Parallel()
	port, log := multiHostSite(t)
	b := startTestBrowser(t, &CDPDriver{Args: []string{"--host-resolver-rules=MAP *.test 127.0.0.1"}})
	site := "http://site.test:" + port
	headers := map[string]string{"authorization": "Bearer abc", "Cookie": "session=1; lang=en", "User-Agent": "custom/1.0"}

	t.Run("headers go to the page's own host and subdomains only", func(t *testing.T) {
		_, kind, err := b.Fetch(t.Context(), jobspec.Fetch{Timeout: "20s", Headers: headers}, site+"/assets")
		if err != nil || kind != "" {
			t.Fatalf("kind %q, err %v", kind, err)
		}
		for target, want := range map[string]bool{
			"site.test/assets": true, "site.test/own.png": true, "api.site.test/sub.png": true,
			"ads.test/ad.png": false, "notsite.test/suffix.png": false,
		} {
			got, ok := log.header(target)
			if !ok {
				t.Errorf("%s was never requested", target)
				continue
			}
			for name, value := range headers {
				if sent := strings.Contains(got.Get(name), value); sent != want {
					t.Errorf("%s: %s is %q, want ours: %v", target, name, got.Get(name), want)
				}
			}
			if got.Get("Accept") == "" {
				t.Errorf("%s: the browser's own headers are gone: %v", target, got)
			}
		}
	})

	t.Run("a Cookie header keeps the site's own cookies", func(t *testing.T) {
		if _, kind, err := b.Fetch(t.Context(), jobspec.Fetch{Timeout: "20s", Headers: headers}, site+"/sets-cookies"); err != nil || kind != "" {
			t.Fatalf("kind %q, err %v", kind, err)
		}
		got, _ := log.header("site.test/after-cookies.png")
		for _, want := range []string{"session=1", "clearance=ok"} {
			if !strings.Contains(got.Get("Cookie"), want) {
				t.Errorf("Cookie %q has no %q", got.Get("Cookie"), want)
			}
		}
	})

	t.Run("headers and redirects", func(t *testing.T) {
		for path, target := range map[string]string{"/to-www": "www.site.test/landing", "/to-other": "ads.test/landing"} {
			result, kind, err := b.Fetch(t.Context(), jobspec.Fetch{Timeout: "20s", Headers: headers}, site+path)
			if err != nil || kind != "" {
				t.Fatalf("%s: kind %q, err %v", path, kind, err)
			}
			if !strings.Contains(string(result.Body), "Landed.") {
				t.Errorf("%s: body %s", path, result.Body)
			}
			got, _ := log.header(target)
			if sent, want := got.Get("Authorization") != "", path == "/to-www"; sent != want {
				t.Errorf("%s: Authorization sent: %v, want %v", target, sent, want)
			}
		}
	})
}

func TestCDPDriverHeadersKeepWhatScriptsSet(t *testing.T) {
	t.Parallel()
	log := &requestLog{seen: map[string]http.Header{}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		log.mu.Lock()
		log.seen[r.URL.Path] = r.Header.Clone()
		log.mu.Unlock()
		w.Header().Set("Content-Type", "text/html")
		if r.URL.Path == "/" {
			fmt.Fprint(w, "<p>"+filler+`</p><script>fetch("/api", {headers: {accept: "application/json", Authorization: "Bearer page"}})</script>`)
		}
	}))
	t.Cleanup(srv.Close)
	b := startTestBrowser(t, &CDPDriver{})
	own := map[string]string{"Accept": "text/html", "authorization": "Bearer mine", "User-Agent": "custom/1.0", "X-Token": "abc"}

	if _, kind, err := b.Fetch(t.Context(), jobspec.Fetch{Timeout: "20s", Headers: own}, srv.URL+"/"); err != nil || kind != "" {
		t.Fatalf("kind %q, err %v", kind, err)
	}

	for path, want := range map[string]map[string]string{
		"/":    {"Accept": "text/html", "Authorization": "Bearer mine", "User-Agent": "custom/1.0", "X-Token": "abc"},
		"/api": {"Accept": "application/json", "Authorization": "Bearer page", "User-Agent": "custom/1.0", "X-Token": "abc"},
	} {
		got, ok := log.header(path)
		if !ok {
			t.Errorf("%s was never requested", path)
		}
		for name, value := range want {
			if values := got.Values(name); !slices.Equal(values, []string{value}) {
				t.Errorf("%s: %s %q, want %q", path, name, values, value)
			}
		}
	}
}

func TestRequestControlCookies(t *testing.T) {
	tests := []struct {
		url        string
		cookie     string
		want       []string
		wantDomain string
		wantSecure bool
		wantErr    string
	}{
		{url: "https://shop.test/a", cookie: "a=1; b=x=y;; c=; ", want: []string{"a=1", "b=x=y", "c="}, wantDomain: ".shop.test", wantSecure: true},
		{url: "https://shop.test/a", cookie: "__Host-id=1", want: []string{"__Host-id=1"}, wantSecure: true},
		{url: "https://shop.test/a", cookie: "__Secure-id=1", want: []string{"__Secure-id=1"}, wantDomain: ".shop.test", wantSecure: true},
		{url: "http://shop.test/a", cookie: "a=1; __Host-id=1", wantErr: `"__Host-id" only to https:// pages`},
		{url: "http://shop.test/a", cookie: "__secure-id=1", wantErr: `"__secure-id" only to https:// pages`},
		{url: "https://shop.test/a", cookie: "a=1; s3cret", wantErr: "without a name"},
		{url: "https://shop.test/a", cookie: "=s3cret", wantErr: "without a name"},
		{url: "http://127.0.0.1:8080/", cookie: "a=1", want: []string{"a=1"}},
		{url: "http://localhost:8080/", cookie: "a=1", want: []string{"a=1"}},
		{url: "http://[::1]:8080/", cookie: "a=1", want: []string{"a=1"}},
	}
	for _, tt := range tests {
		t.Run(tt.url+" "+tt.cookie, func(t *testing.T) {
			page, err := url.Parse(tt.url)
			if err != nil {
				t.Fatal(err)
			}
			c := &requestControl{page: page, req: PageRequest{Headers: map[string]string{"cookie": tt.cookie}}}

			cookies, err := c.cookies()

			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) || strings.Contains(err.Error(), "s3cret") {
					t.Errorf("err %v, want one with %q and no cookie value", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, cookie := range cookies {
				got = append(got, cookie.Name+"="+cookie.Value)
				if cookie.Domain != tt.wantDomain || cookie.Secure != tt.wantSecure {
					t.Errorf("%s: domain %q, secure %v; want %q, %v", cookie.Name, cookie.Domain, cookie.Secure, tt.wantDomain, tt.wantSecure)
				}
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("cookies %q, want %q", got, tt.want)
			}
		})
	}
}

func TestCDPDriverSendsCookiesToAnIPAddress(t *testing.T) {
	t.Parallel()
	var got atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			got.Store(r.Header.Get("Cookie"))
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, "<html><body><p>"+filler+"</p></body></html>")
	}))
	defer srv.Close()
	b := startTestBrowser(t, &CDPDriver{})

	_, kind, err := b.Fetch(t.Context(), jobspec.Fetch{Timeout: "20s", Headers: map[string]string{"Cookie": "session=1"}}, srv.URL)

	if err != nil || kind != "" || got.Load() != "session=1" {
		t.Errorf("Cookie %q, kind %q, err %v; want session=1", got.Load(), kind, err)
	}
}

func TestCDPDriverRedirectPolicy(t *testing.T) {
	t.Parallel()
	port, log := multiHostSite(t)
	b := startTestBrowser(t, &CDPDriver{Args: []string{"--host-resolver-rules=MAP *.test 127.0.0.1"}})
	ctx := WithRedirectPolicy(t.Context(), func(target string) bool { return strings.Contains(target, "www.site.test") })

	tests := []struct {
		path        string
		wantBlocked bool
		wantBody    string
	}{
		{path: "/to-other", wantBlocked: true},
		{path: "/js-to-other", wantBlocked: true},
		{path: "/item", wantBlocked: true},
		{path: "/to-www", wantBody: "Landed."},
		{path: "/clears", wantBody: "Cleared."},
	}
	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			result, _, err := b.Fetch(ctx, jobspec.Fetch{Timeout: "20s"}, "http://site.test:"+port+tt.path)

			if tt.wantBlocked {
				if !errors.Is(err, ErrRedirectBlocked) {
					t.Errorf("err %v, want %v", err, ErrRedirectBlocked)
				}
				return
			}
			if err != nil || !strings.Contains(string(result.Body), tt.wantBody) {
				t.Errorf("result %+v, err %v, want a body with %q", result, err, tt.wantBody)
			}
		})
	}
	for _, refused := range []string{"ads.test/landing", "site.test/item?private=1"} {
		if _, ok := log.header(refused); ok {
			t.Errorf("%s was refused but still requested", refused)
		}
	}
}
