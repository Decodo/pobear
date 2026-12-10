package tiers

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"github.com/Decodo/pobear/pkg/fault"
	"github.com/Decodo/pobear/pkg/jobspec"
)

func TestClassifyDefaultStatus(t *testing.T) {
	cases := []struct {
		status int
		want   fault.Kind
	}{
		{status: 200, want: ""},
		{status: 201, want: ""},
		{status: 299, want: ""},
		{status: 300, want: fault.HTTP},
		{status: 403, want: fault.Blocked},
		{status: 404, want: fault.HTTP},
		{status: 429, want: fault.RateLimit},
		{status: 500, want: fault.HTTP},
	}

	for _, c := range cases {
		t.Run(strconv.Itoa(c.status), func(t *testing.T) {
			got := classifyDefaultStatus(c.status)
			if got != c.want {
				t.Errorf("classifyDefaultStatus(%d) = %q, want %q", c.status, got, c.want)
			}
		})
	}
}

func TestClassifyResponseBlockPages(t *testing.T) {
	cases := []struct {
		name       string
		status     int
		body       string
		wantKind   fault.Kind
		wantErr    string
		wantReason string
	}{
		{name: "plain page", status: 200, body: "<html><body><p>A normal article page, with a few sentences of visible text. Long enough to pass.</p></body></html>", wantKind: "", wantReason: ""},
		{name: "amazon", status: 200, body: `<form action="/errors/validateCaptcha">`, wantKind: fault.Blocked, wantErr: "block page detected (amazon)", wantReason: "block-page:amazon"},
		{name: "cloudflare", status: 200, body: `<script>window._cf_chl_opt={}</script>`, wantKind: fault.Blocked, wantErr: "block page detected (cloudflare)", wantReason: "block-page:cloudflare"},
		{name: "datadome", status: 200, body: `<iframe src="https://geo.captcha-delivery.com/x">`, wantKind: fault.Blocked, wantErr: "block page detected (datadome)", wantReason: "block-page:datadome"},
		{name: "perimeterx", status: 200, body: `<div id="px-captcha"></div>`, wantKind: fault.Blocked, wantErr: "block page detected (perimeterx)", wantReason: "block-page:perimeterx"},
		{name: "google", status: 200, body: `<a href="/sorry?emsg=SG_REL">`, wantKind: fault.Blocked, wantErr: "block page detected (google)", wantReason: "block-page:google"},
		{name: "marker on a 404 stays http", status: 404, body: `<div id="px-captcha"></div>`, wantKind: fault.HTTP, wantErr: "http status 404", wantReason: "status-404"},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			kind, reason, err := classifyResponse(c.status, nil, false, "", []byte(c.body))
			if kind != c.wantKind {
				t.Errorf("kind = %q, want %q", kind, c.wantKind)
			}
			if reason != c.wantReason {
				t.Errorf("reason = %q, want %q", reason, c.wantReason)
			}
			if c.wantErr == "" {
				if err != nil {
					t.Errorf("expected no error, got %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), c.wantErr) {
				t.Errorf("error = %v, want it to contain %q", err, c.wantErr)
			}
		})
	}
}

func TestClassifyResponseNearEmpty(t *testing.T) {
	const jsShell = `<!doctype html><html><head><title>Just a moment...</title><script>start()</script></head><body><div id="root"></div></body></html>`

	cases := []struct {
		name        string
		status      int
		contentType string
		noRedirects bool
		body        string
		wantKind    fault.Kind
		wantErr     string
		wantReason  string
	}{
		{name: "empty html", status: 200, contentType: "text/html", body: "", wantKind: fault.Blocked, wantErr: "http status 200: near-empty page (0 visible characters)", wantReason: "empty-page"},
		{name: "js shell", status: 200, contentType: "text/html; charset=utf-8", body: jsShell, wantKind: fault.Blocked, wantErr: "near-empty page (0 visible characters)", wantReason: "empty-page"},
		{name: "js shell without content type", status: 200, body: jsShell, wantKind: fault.Blocked, wantErr: "near-empty page", wantReason: "empty-page"},
		{name: "short json", status: 200, contentType: "application/json", body: "{}", wantKind: "", wantReason: ""},
		{name: "short plain text", status: 200, contentType: "text/plain", body: "ok", wantKind: "", wantReason: ""},
		{name: "empty json", status: 200, contentType: "application/json", body: "  \n", wantKind: fault.Blocked, wantErr: "near-empty page (0 visible characters)", wantReason: "empty-page"},
		{name: "204 no content", status: 204, body: "", wantKind: "", wantReason: ""},
		{name: "redirect with no-redirects", status: 302, noRedirects: true, body: "", wantKind: "", wantReason: ""},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			header := http.Header{}
			if c.contentType != "" {
				header.Set("Content-Type", c.contentType)
			}
			kind, reason, err := classifyResponse(c.status, header, c.noRedirects, "", []byte(c.body))
			if kind != c.wantKind {
				t.Errorf("kind = %q, want %q", kind, c.wantKind)
			}
			if reason != c.wantReason {
				t.Errorf("reason = %q, want %q", reason, c.wantReason)
			}
			if c.wantErr == "" {
				if err != nil {
					t.Errorf("expected no error, got %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), c.wantErr) {
				t.Errorf("error = %v, want it to contain %q", err, c.wantErr)
			}
		})
	}
}

func TestClassifyResponseHeaderAndCookieSignals(t *testing.T) {
	const normalPage = "<html><body><p>A normal article page, with a few sentences of visible text. Long enough to pass.</p></body></html>"

	cases := []struct {
		name        string
		status      int
		noRedirects bool
		header      http.Header
		body        string
		wantKind    fault.Kind
		wantReason  string
	}{
		{name: "cf-mitigated on a 302 under no-redirects", status: 302, noRedirects: true, header: http.Header{"Cf-Mitigated": {"challenge"}}, wantKind: fault.Blocked, wantReason: "challenge-header:cloudflare"},
		{name: "_abck on a 302 under no-redirects stays a success", status: 302, noRedirects: true, header: http.Header{"Set-Cookie": {"_abck=abc; Path=/"}}, wantKind: "", wantReason: ""},
		{name: "_abck on a 300 with redirects on stays http", status: 300, header: http.Header{"Set-Cookie": {"_abck=abc"}}, wantKind: fault.HTTP, wantReason: "status-300"},
		{name: "cf-mitigated on a 403", status: 403, header: http.Header{"Cf-Mitigated": {"challenge"}}, body: "Just a moment...", wantKind: fault.Blocked, wantReason: "challenge-header:cloudflare"},
		{name: "cf-mitigated on a normal 200", status: 200, header: http.Header{"Cf-Mitigated": {"challenge"}}, body: normalPage, wantKind: fault.Blocked, wantReason: "challenge-header:cloudflare"},
		{name: "cf-mitigated value is case-insensitive", status: 403, header: http.Header{"Cf-Mitigated": {" Challenge "}}, wantKind: fault.Blocked, wantReason: "challenge-header:cloudflare"},
		{name: "other cf-mitigated value is ignored", status: 200, header: http.Header{"Cf-Mitigated": {"managed"}}, body: normalPage, wantKind: "", wantReason: ""},
		{name: "challenge header beats block page", status: 200, header: http.Header{"Cf-Mitigated": {"challenge"}}, body: "<script>window._cf_chl_opt={}</script>", wantKind: fault.Blocked, wantReason: "challenge-header:cloudflare"},
		{name: "_abck on a normal 200", status: 200, header: http.Header{"Set-Cookie": {"_abck=abc; Path=/"}}, body: normalPage, wantKind: "", wantReason: ""},
		{name: "_abck on a near-empty 200", status: 200, header: http.Header{"Set-Cookie": {"_abck=abc; Path=/"}}, body: "", wantKind: fault.Blocked, wantReason: "vendor-cookie:akamai"},
		{name: "cookie found after other cookies", status: 200, header: http.Header{"Set-Cookie": {"session=1", "lang=en", "datadome=xyz; Secure"}}, body: "", wantKind: fault.Blocked, wantReason: "vendor-cookie:datadome"},
		{name: "datadome on a 403", status: 403, header: http.Header{"Set-Cookie": {"datadome=xyz"}}, wantKind: fault.Blocked, wantReason: "vendor-cookie:datadome"},
		{name: "imperva prefix on a 400", status: 400, header: http.Header{"Set-Cookie": {"incap_ses_123_456=abc"}}, wantKind: fault.Blocked, wantReason: "vendor-cookie:imperva"},
		{name: "perimeterx prefix on a 500", status: 500, header: http.Header{"Set-Cookie": {"_px3=abc"}}, wantKind: fault.Blocked, wantReason: "vendor-cookie:perimeterx"},
		{name: "_abck on a 404 stays http", status: 404, header: http.Header{"Set-Cookie": {"_abck=abc"}}, wantKind: fault.HTTP, wantReason: "status-404"},
		{name: "_abck on a 410 stays http", status: 410, header: http.Header{"Set-Cookie": {"_abck=abc"}}, wantKind: fault.HTTP, wantReason: "status-410"},
		{name: "429 with a cookie stays rateLimit", status: 429, header: http.Header{"Set-Cookie": {"datadome=xyz"}}, wantKind: fault.RateLimit, wantReason: "status-429"},
		{name: "401 with a cookie stays auth", status: 401, header: http.Header{"Set-Cookie": {"_abck=abc"}}, wantKind: fault.Auth, wantReason: "status-401"},
		{name: "503 without signals", status: 503, wantKind: fault.Blocked, wantReason: "status-503"},
		{name: "unrelated cookie on a 500", status: 500, header: http.Header{"Set-Cookie": {"px=1"}}, wantKind: fault.HTTP, wantReason: "status-500"},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			kind, reason, err := classifyResponse(c.status, c.header, c.noRedirects, "", []byte(c.body))
			if kind != c.wantKind {
				t.Errorf("kind = %q, want %q", kind, c.wantKind)
			}
			if reason != c.wantReason {
				t.Errorf("reason = %q, want %q", reason, c.wantReason)
			}
			if (c.wantKind == "") != (err == nil) {
				t.Errorf("err = %v, want an error only when kind is set", err)
			}
		})
	}
}

func TestClassifyResponseExpect(t *testing.T) {
	const product = `<html><body><h1 id="title">Blue kettle</h1><p>A long enough product description for the near-empty check to pass.</p></body></html>`
	const noTitle = `<html><body><p>Please verify you are human. This page has plenty of visible text but no product title on it.</p></body></html>`

	cases := []struct {
		name        string
		status      int
		header      http.Header
		noRedirects bool
		expect      string
		body        string
		wantKind    fault.Kind
		wantReason  string
		wantErr     string
	}{
		{name: "selector matches", status: 200, expect: "#title", body: product},
		{name: "selector missing", status: 200, expect: "#title", body: noTitle, wantKind: fault.Blocked, wantReason: "expect", wantErr: `tiers: http status 200: no element matches expect selector "#title"`},
		{name: "short page that matches is not near-empty", status: 200, expect: ".price", body: `<span class="price">9.99</span>`},
		{name: "empty page that misses is expect, not empty-page", status: 200, expect: ".price", body: "", wantKind: fault.Blocked, wantReason: "expect"},
		{name: "vendor cookie on a short miss is still expect", status: 200, header: http.Header{"Set-Cookie": {"_abck=abc"}}, expect: ".price", body: "<p>hi</p>", wantKind: fault.Blocked, wantReason: "expect"},
		{name: "group matches when any part does", status: 200, expect: ".price, #title", body: product},
		{name: "other 2xx is checked", status: 203, expect: ".price", body: product, wantKind: fault.Blocked, wantReason: "expect", wantErr: "http status 203"},
		{name: "json body never matches", status: 200, header: http.Header{"Content-Type": {"application/json"}}, expect: "#title", body: `{"title":"Blue kettle"}`, wantKind: fault.Blocked, wantReason: "expect"},
		{name: "204 is not checked", status: 204, expect: "#title"},
		{name: "redirect under noRedirects is not checked", status: 302, noRedirects: true, expect: "#title"},
		{name: "block page wins over a match", status: 200, expect: "#title", body: product + "<script>window._cf_chl_opt={}</script>", wantKind: fault.Blocked, wantReason: "block-page:cloudflare"},
		{name: "challenge header wins over a match", status: 200, header: http.Header{"Cf-Mitigated": {"challenge"}}, expect: "#title", body: product, wantKind: fault.Blocked, wantReason: "challenge-header:cloudflare"},
		{name: "403 with a match stays status-403", status: 403, expect: "#title", body: product, wantKind: fault.Blocked, wantReason: "status-403"},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			kind, reason, err := classifyResponse(c.status, c.header, c.noRedirects, c.expect, []byte(c.body))
			if kind != c.wantKind {
				t.Errorf("kind = %q, want %q", kind, c.wantKind)
			}
			if reason != c.wantReason {
				t.Errorf("reason = %q, want %q", reason, c.wantReason)
			}
			if (c.wantKind == "") != (err == nil) {
				t.Errorf("err = %v, want an error only when kind is set", err)
			}
			if c.wantErr != "" && (err == nil || !strings.Contains(err.Error(), c.wantErr)) {
				t.Errorf("error = %v, want it to contain %q", err, c.wantErr)
			}
		})
	}
}

func TestDoHTTPFetchExpectMissIsBlocked(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("<html><body><p>A normal-looking page with enough visible text to pass the near-empty check.</p></body></html>"))
	}))
	defer srv.Close()

	l := &Local{Client: srv.Client()}
	res, kind, err := l.Fetch(t.Context(), jobspec.Fetch{Profile: "chrome", Expect: ".price"}, srv.URL)
	if kind != fault.Blocked {
		t.Errorf("kind = %q, want %q (err: %v)", kind, fault.Blocked, err)
	}
	if res == nil || res.Status != 200 || res.Reason != "expect" {
		t.Errorf("result = %+v, want the 200 result with reason \"expect\"", res)
	}
}

func TestDoHTTPFetchEmptyPageIsBlocked(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
	}))
	defer srv.Close()

	l := &Local{Client: srv.Client()}
	res, kind, err := l.Fetch(t.Context(), jobspec.Fetch{Profile: "chrome"}, srv.URL)
	if kind != fault.Blocked {
		t.Errorf("kind = %q, want %q (err: %v)", kind, fault.Blocked, err)
	}
	if res == nil || res.Status != 200 || res.Reason != "empty-page" {
		t.Errorf("result = %+v, want the 200 result with reason \"empty-page\" kept alongside the fault", res)
	}
}

func TestReadBodyAsUTF8DecodesDeclaredCharset(t *testing.T) {
	latin1 := []byte("Caf\xe9 na\xefve")

	cases := []struct {
		name        string
		contentType string
		body        []byte
		want        string
	}{
		{name: "charset in header", contentType: "text/html; charset=ISO-8859-1", body: latin1, want: "Café naïve"},
		{name: "utf-8 passes through", contentType: "text/html; charset=utf-8", body: []byte("Café naïve"), want: "Café naïve"},
		{name: "unknown charset label is sniffed", contentType: "text/html; charset=nonsense-9000", body: latin1, want: "Café naïve"},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			resp := &http.Response{
				Header: http.Header{"Content-Type": []string{c.contentType}},
				Body:   io.NopCloser(bytes.NewReader(c.body)),
			}
			got, err := readBodyAsUTF8(resp)
			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if string(got) != c.want {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}

func TestReadBodyAsUTF8LeavesBinaryBodiesAlone(t *testing.T) {
	png := []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A, 0xFF, 0xFE}
	resp := &http.Response{
		Header: http.Header{"Content-Type": []string{"image/png"}},
		Body:   io.NopCloser(bytes.NewReader(png)),
	}

	got, err := readBodyAsUTF8(resp)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if !bytes.Equal(got, png) {
		t.Errorf("binary body was transcoded: got % x, want % x", got, png)
	}
}

func TestClassifyDefaultStatusMapsAuthStatuses(t *testing.T) {
	for _, status := range []int{401, 407} {
		if got := classifyDefaultStatus(status); got != fault.Auth {
			t.Errorf("classifyDefaultStatus(%d) = %q, want %q", status, got, fault.Auth)
		}
	}
}

func TestTransportFault(t *testing.T) {
	socketTimeout := &net.OpError{Op: "read", Net: "tcp", Err: os.NewSyscallError("read", syscall.ETIMEDOUT)}
	cases := []struct {
		name string
		err  error
		want fault.Kind
	}{
		{"context deadline", fmt.Errorf("get: %w", context.DeadlineExceeded), fault.Timeout},
		{"socket timeout", socketTimeout, fault.Timeout},
		{"connection refused", &net.OpError{Op: "dial", Net: "tcp", Err: os.NewSyscallError("connect", syscall.ECONNREFUSED)}, fault.Network},
		{"other", errors.New("boom"), fault.Network},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := transportFault(c.err); got != c.want {
				t.Errorf("transportFault(%v) = %q, want %q", c.err, got, c.want)
			}
		})
	}
}

func TestDoHTTPFetchProfileHeaders(t *testing.T) {
	cases := []struct {
		name  string
		cfg   jobspec.Fetch
		check func(t *testing.T, h http.Header)
	}{
		{"chrome sends its defaults", jobspec.Fetch{Profile: "chrome"}, wantProfileDefaults("chrome")},
		{"firefox sends its defaults", jobspec.Fetch{Profile: "firefox"}, wantProfileDefaults("firefox")},
		{"safari sends its defaults and no fetch metadata", jobspec.Fetch{Profile: "safari"}, func(t *testing.T, h http.Header) {
			wantProfileDefaults("safari")(t, h)
			if v := h.Values("Sec-Fetch-Site"); len(v) > 0 {
				t.Errorf("Sec-Fetch-Site = %q, want it absent", v)
			}
		}},
		{"user header overrides a default in any case", jobspec.Fetch{Profile: "chrome", Headers: map[string]string{"user-agent": "x"}}, func(t *testing.T, h http.Header) {
			if v := h.Values("User-Agent"); len(v) != 1 || v[0] != "x" {
				t.Errorf("User-Agent = %q, want exactly [\"x\"]", v)
			}
			if got, want := h.Get("Sec-Ch-Ua"), profileHeaders["chrome"]["Sec-Ch-Ua"]; got != want {
				t.Errorf("Sec-Ch-Ua = %q, want the chrome default %q", got, want)
			}
		}},
		{"no profile sends no defaults", jobspec.Fetch{}, func(t *testing.T, h http.Header) {
			if got := h.Get("User-Agent"); got != "Go-http-client/1.1" {
				t.Errorf("User-Agent = %q, want Go's default", got)
			}
			if v := h.Values("Sec-Ch-Ua"); len(v) > 0 {
				t.Errorf("Sec-Ch-Ua = %q, want it absent", v)
			}
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			c.check(t, fetchCapturingHeaders(t, c.cfg))
		})
	}
}

func wantProfileDefaults(profile string) func(t *testing.T, h http.Header) {
	return func(t *testing.T, h http.Header) {
		t.Helper()
		defaults := profileHeaders[profile]
		if len(defaults) == 0 {
			t.Fatalf("no default headers for profile %q", profile)
		}
		for name, want := range defaults {
			if got := h.Get(name); got != want {
				t.Errorf("%s = %q, want %q", name, got, want)
			}
		}
	}
}

func fetchCapturingHeaders(t *testing.T, cfg jobspec.Fetch) http.Header {
	t.Helper()
	got := make(chan http.Header, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got <- r.Header.Clone()
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()

	l := &Local{Client: srv.Client()}
	if _, _, err := l.Fetch(t.Context(), cfg, srv.URL); err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	return <-got
}

func TestDoHTTPFetchRedirectReferer(t *testing.T) {
	cases := []struct {
		name    string
		headers map[string]string
		want    []string
	}{
		{"the referer Go adds is dropped", nil, nil},
		{"a user-set referer is kept", map[string]string{"Referer": "https://example.com/"}, []string{"https://example.com/"}},
		{"a user-set empty referer is kept empty", map[string]string{"Referer": ""}, []string{""}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := make(chan http.Header, 1)
			mux := http.NewServeMux()
			mux.Handle("/a", http.RedirectHandler("/b", http.StatusMovedPermanently))
			mux.HandleFunc("/b", func(w http.ResponseWriter, r *http.Request) {
				got <- r.Header.Clone()
				_, _ = w.Write([]byte("ok"))
			})
			srv := httptest.NewServer(mux)
			defer srv.Close()

			l := &Local{Client: srv.Client()}
			cfg := jobspec.Fetch{Profile: "chrome", Headers: c.headers}
			if _, _, err := l.Fetch(t.Context(), cfg, srv.URL+"/a"); err != nil {
				t.Fatalf("Fetch: %v", err)
			}
			h := <-got
			if v := h.Values("Referer"); !slices.Equal(v, c.want) {
				t.Errorf("Referer on the redirected request = %q, want %q", v, c.want)
			}
			wantProfileDefaults("chrome")(t, h)
		})
	}
}

func TestDoHTTPFetchStillDecodesGzip(t *testing.T) {
	gotAcceptEncoding := make(chan string, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAcceptEncoding <- r.Header.Get("Accept-Encoding")
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Content-Encoding", "gzip")
		gz := gzip.NewWriter(w)
		_, _ = gz.Write([]byte("hello, decoded"))
		_ = gz.Close()
	}))
	defer srv.Close()

	l := &Local{Client: srv.Client()}
	res, _, err := l.Fetch(t.Context(), jobspec.Fetch{Profile: "chrome"}, srv.URL)
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if got := <-gotAcceptEncoding; got != "gzip" {
		t.Errorf("Accept-Encoding = %q, want Go's transport-added \"gzip\"", got)
	}
	if got := string(res.Body); got != "hello, decoded" {
		t.Errorf("Body = %q, want the decoded text", got)
	}
}

func TestClassifyResponseDoubledContentType(t *testing.T) {
	header := http.Header{}
	header.Add("Content-Type", "text/plain")
	header.Add("Content-Type", "text/html")
	body := []byte(`<div id="root"></div><script>app()</script>`)

	kind, reason, err := classifyResponse(200, header, false, "", body)
	if kind != fault.Blocked || reason != "empty-page" || err == nil {
		t.Fatalf("classifyResponse = %q, %q, %v, want blocked, empty-page and an error", kind, reason, err)
	}
}
