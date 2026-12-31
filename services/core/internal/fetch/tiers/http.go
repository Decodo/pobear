package tiers

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"strings"
	"time"

	"golang.org/x/net/html/charset"

	"github.com/Decodo/pobear/pkg/fault"
	"github.com/Decodo/pobear/pkg/jobspec"
)

const bodySnippetLimit = 500

const maxRedirects = 10

func bodySnippet(b []byte) string {
	s := strings.TrimSpace(string(b))
	if len(s) > bodySnippetLimit {
		return s[:bodySnippetLimit] + "…"
	}
	return s
}

func doHTTPFetch(ctx context.Context, client *http.Client, cfg jobspec.Fetch, url string) (*Result, fault.Kind, error) {
	if cfg.Timeout != "" {
		if d, err := time.ParseDuration(cfg.Timeout); err == nil {
			var cancel context.CancelFunc
			ctx, cancel = context.WithTimeout(ctx, d)
			defer cancel()
		}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fault.Network, notSent(err)
	}
	applyHeaders(req, profileHeaders[cfg.Profile])
	applyHeaders(req, cfg.Headers)

	allow := redirectPolicyFrom(ctx)
	c := *client
	c.CheckRedirect = func(next *http.Request, via []*http.Request) error {
		if cfg.NoRedirects {
			return http.ErrUseLastResponse
		}
		if allow != nil && !allow(next.URL.String()) {
			return ErrRedirectBlocked
		}
		if len(via) >= maxRedirects {
			return fmt.Errorf("stopped after %d redirects", maxRedirects)
		}
		if ref, set := via[0].Header["Referer"]; set {
			next.Header["Referer"] = ref
		} else {
			next.Header.Del("Referer")
		}
		return nil
	}
	client = &c

	resp, err := client.Do(req)
	if err != nil {
		return nil, transportFault(err), err
	}
	defer resp.Body.Close()

	body, err := readBodyAsUTF8(resp)
	if err != nil {
		return nil, transportFault(err), err
	}

	result := &Result{Status: resp.StatusCode, Body: body, FinalURL: resp.Request.URL.String()}
	kind, reason, classifyErr := classifyResponse(resp.StatusCode, resp.Header, cfg.NoRedirects, cfg.Expect, body)
	result.Reason = reason
	return result, kind, classifyErr
}

func transportFault(err error) fault.Kind {
	var netErr net.Error
	if errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &netErr) && netErr.Timeout()) {
		return fault.Timeout
	}
	return fault.Network
}

func applyHeaders(req *http.Request, headers map[string]string) {
	for k, v := range headers {
		req.Header.Set(k, v)
	}
}

func classifyResponse(status int, header http.Header, noRedirects bool, expect string, body []byte) (fault.Kind, string, error) {
	if vendor, ok := signals.challengeHeader(header); ok {
		return fault.Blocked, "challenge-header:" + vendor, fmt.Errorf("tiers: http status %d: challenge header (%s)", status, vendor)
	}
	if noRedirects && status >= 300 && status < 400 {
		return "", "", nil
	}

	kind := classifyDefaultStatus(status)
	if status == http.StatusServiceUnavailable {
		kind = fault.Blocked
	}
	if kind == "" {
		if vendor, ok := signals.blockPage(body); ok {
			return fault.Blocked, "block-page:" + vendor, fmt.Errorf("tiers: http status %d: block page detected (%s)", status, vendor)
		}
		if expect != "" {
			return checkExpect("http", status, expect, body)
		}
		visible, empty := signals.emptyPage(status, header.Values("Content-Type"), body)
		if !empty {
			return "", "", nil
		}
		if vendor, ok := signals.vendorCookie(header); ok {
			return fault.Blocked, "vendor-cookie:" + vendor, fmt.Errorf("tiers: http status %d: near-empty page with vendor cookie (%s)", status, vendor)
		}
		return fault.Blocked, "empty-page", fmt.Errorf("tiers: http status %d: near-empty page (%d visible characters)", status, visible)
	}

	reason := fmt.Sprintf("status-%d", status)
	msg := fmt.Sprintf("tiers: http status %d", status)
	if vendorCookieApplies(kind, status) {
		if vendor, ok := signals.vendorCookie(header); ok {
			kind = fault.Blocked
			reason = "vendor-cookie:" + vendor
			msg += fmt.Sprintf(": vendor cookie (%s)", vendor)
		}
	}
	if snippet := bodySnippet(body); snippet != "" {
		return kind, reason, fmt.Errorf("%s: %s", msg, snippet)
	}
	return kind, reason, errors.New(msg)
}

func vendorCookieApplies(kind fault.Kind, status int) bool {
	if status < 400 || status == http.StatusNotFound || status == http.StatusGone {
		return false
	}
	return kind == fault.Blocked || kind == fault.HTTP
}

func classifyDefaultStatus(status int) fault.Kind {
	switch {
	case status >= 200 && status < 300:
		return ""
	case status == 401 || status == 407:
		return fault.Auth
	case status == 403:
		return fault.Blocked
	case status == 429:
		return fault.RateLimit
	default:
		return fault.HTTP
	}
}

func readBodyAsUTF8(resp *http.Response) ([]byte, error) {
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	return bodyAsUTF8(raw, resp.Header.Get("Content-Type")), nil
}

func bodyAsUTF8(raw []byte, contentType string) []byte {
	if !isTextualContentType(contentType) {
		return raw
	}
	r, err := charset.NewReader(bytes.NewReader(raw), contentType)
	if err != nil {
		return raw
	}
	decoded, err := io.ReadAll(r)
	if err != nil {
		return raw
	}
	return decoded
}

func isTextualContentType(contentType string) bool {
	if contentType == "" {
		return true
	}
	mediaType, _, err := mime.ParseMediaType(contentType)
	if err != nil {
		return false
	}
	return strings.HasPrefix(mediaType, "text/") ||
		mediaType == "application/xhtml+xml" ||
		mediaType == "application/xml"
}

type redirectPolicyKey struct{}

func WithRedirectPolicy(ctx context.Context, allow func(target string) bool) context.Context {
	if allow == nil {
		return ctx
	}
	return context.WithValue(ctx, redirectPolicyKey{}, allow)
}

func redirectPolicyFrom(ctx context.Context) func(string) bool {
	allow, _ := ctx.Value(redirectPolicyKey{}).(func(string) bool)
	return allow
}

var ErrRedirectBlocked = errors.New("redirect target is not allowed")
