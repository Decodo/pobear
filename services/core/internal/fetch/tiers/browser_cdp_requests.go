package tiers

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/netip"
	neturl "net/url"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/chromedp/cdproto/cdp"
	cdpfetch "github.com/chromedp/cdproto/fetch"
	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/chromedp"
	"golang.org/x/net/idna"

	"github.com/Decodo/pobear/pkg/fault"
)

type requestControl struct {
	req       PageRequest
	page      *neturl.URL
	proxyUser *neturl.Userinfo

	tabCtx context.Context
	target *chromedp.Target

	mu       sync.Mutex
	started  bool
	answered map[cdpfetch.RequestID]bool
	opened   *openedFile

	proxyRefused    atomic.Bool
	redirectBlocked atomic.Bool
}

func newRequestControl(tabCtx context.Context, req PageRequest, proxyUser *neturl.Userinfo) (*requestControl, error) {
	page, err := neturl.Parse(req.URL)
	if err != nil {
		return nil, err
	}
	if host, err := idna.Lookup.ToASCII(page.Hostname()); err == nil {
		page.Host = strings.Replace(page.Host, page.Hostname(), host, 1)
	}
	return &requestControl{
		req: req, page: page, proxyUser: proxyUser,
		tabCtx: tabCtx, target: chromedp.FromContext(tabCtx).Target,
		answered: map[cdpfetch.RequestID]bool{},
	}, nil
}

func (c *requestControl) enable(ctx context.Context) error {
	cookies, err := c.cookies()
	if err != nil {
		return err
	}
	if len(cookies) > 0 {
		if err := call(ctx, network.SetCookies, network.SetCookiesParams{Cookies: cookies}); err != nil {
			return fmt.Errorf("tiers: the browser refused the Cookie header: %w", err)
		}
	}
	params := cdpfetch.EnableParams{Patterns: []*cdpfetch.RequestPattern{
		{ResourceType: network.ResourceTypeDocument, RequestStage: cdpfetch.RequestStageResponse},
	}}
	switch {
	case c.proxyUser != nil:
		handle := true
		params.HandleAuthRequests = &handle
		params.Patterns = append(params.Patterns, &cdpfetch.RequestPattern{})
	case len(c.req.Headers) > 0:
		params.Patterns = append(params.Patterns, &cdpfetch.RequestPattern{})
	case c.req.AllowRedirect != nil:
		params.Patterns = append(params.Patterns, &cdpfetch.RequestPattern{ResourceType: network.ResourceTypeDocument})
	}
	if err := chromedp.Listen(c.tabCtx, c.observe); err != nil {
		return err
	}
	return call(ctx, cdpfetch.Enable, params)
}

func (c *requestControl) cookies() ([]*network.CookieParam, error) {
	host := c.page.Hostname()
	domain := "." + host
	if _, err := netip.ParseAddr(host); err == nil || !strings.Contains(host, ".") {
		domain = ""
	}
	var out []*network.CookieParam
	for header, line := range c.req.Headers {
		if !strings.EqualFold(header, "Cookie") {
			continue
		}
		for pair := range strings.SplitSeq(line, ";") {
			pair = strings.TrimSpace(pair)
			if pair == "" {
				continue
			}
			name, value, ok := strings.Cut(pair, "=")
			if !ok || name == "" {
				return nil, errors.New("tiers: a browser can only send cookies written as name=value, and the Cookie header has one without a name")
			}
			hostOnly := strings.HasPrefix(strings.ToLower(name), "__host-")
			if c.page.Scheme != "https" && (hostOnly || strings.HasPrefix(strings.ToLower(name), "__secure-")) {
				return nil, fmt.Errorf("tiers: a browser sends the cookie %q only to https:// pages", name)
			}
			cookie := &network.CookieParam{
				Name: name, Value: value, URL: c.page.Scheme + "://" + c.page.Host + "/",
				Domain: domain, Path: "/", Secure: c.page.Scheme == "https",
			}
			if hostOnly {
				cookie.Domain = ""
			}
			out = append(out, cookie)
		}
	}
	return out, nil
}

func (c *requestControl) err() error {
	if c.proxyRefused.Load() {
		return &browserError{kind: fault.Auth, msg: "tiers: the proxy rejected its username or password"}
	}
	if c.redirectBlocked.Load() {
		return ErrRedirectBlocked
	}
	return nil
}

func (c *requestControl) observe(ev any) {
	switch e := ev.(type) {
	case *cdpfetch.EventRequestPaused:
		if e.ResponseStatusCode != 0 || e.ResponseErrorReason != "" {
			go c.continueResponse(e, c.openFile(e))
			return
		}
		go c.continueRequest(e, c.isRedirect(e))
	case *cdpfetch.EventAuthRequired:
		go c.answerLogin(e)
	}
}

func (c *requestControl) isRedirect(e *cdpfetch.EventRequestPaused) bool {
	if !c.isMainPage(e) {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	first := !c.started
	c.started = true
	return !first
}

func (c *requestControl) isMainPage(e *cdpfetch.EventRequestPaused) bool {
	return e.ResourceType == network.ResourceTypeDocument && string(e.FrameID) == string(c.target.TargetID)
}

func (c *requestControl) continueRequest(e *cdpfetch.EventRequestPaused, redirect bool) {
	target, err := neturl.Parse(e.Request.URL)
	reload := err == nil && e.RedirectedRequestID == "" && c.samePage(target)
	if redirect && c.req.AllowRedirect != nil && !reload && !c.req.AllowRedirect(e.Request.URL) {
		c.redirectBlocked.Store(true)
		_, _ = cdp.Call(c.tabCtx, c.target, cdpfetch.FailRequest, cdpfetch.FailRequestParams{RequestID: e.RequestID, ErrorReason: network.ErrorReasonBlockedByClient})
		return
	}
	params := cdpfetch.ContinueRequestParams{RequestID: e.RequestID}
	if err == nil && len(c.req.Headers) > 0 && c.ownHost(target) {
		params.Headers = mergeHeaders(e.Request.Headers, c.req.Headers, c.isMainPage(e))
	}
	_, _ = cdp.Call(c.tabCtx, c.target, cdpfetch.ContinueRequest, params)
}

func (c *requestControl) samePage(u *neturl.URL) bool {
	return strings.EqualFold(u.Host, c.page.Host) && strings.Trim(u.Path, "/") == strings.Trim(c.page.Path, "/")
}

func (c *requestControl) ownHost(u *neturl.URL) bool {
	host, own := strings.ToLower(u.Hostname()), strings.ToLower(c.page.Hostname())
	return host == own || strings.HasSuffix(host, "."+own)
}

func (c *requestControl) answerLogin(e *cdpfetch.EventAuthRequired) {
	fromProxy := c.proxyUser != nil && e.AuthChallenge.Source == cdpfetch.AuthChallengeSourceProxy
	c.mu.Lock()
	again := c.answered[e.RequestID]
	c.answered[e.RequestID] = again || fromProxy
	c.mu.Unlock()

	answer := &cdpfetch.AuthChallengeResponse{Response: cdpfetch.AuthChallengeResponseResponseCancelAuth}
	switch {
	case fromProxy && again:
		c.proxyRefused.Store(true)
	case fromProxy:
		password, _ := c.proxyUser.Password()
		answer = &cdpfetch.AuthChallengeResponse{
			Response: cdpfetch.AuthChallengeResponseResponseProvideCredentials,
			Username: c.proxyUser.Username(),
			Password: password,
		}
	}
	_, _ = cdp.Call(c.tabCtx, c.target, cdpfetch.ContinueWithAuth, cdpfetch.ContinueWithAuthParams{RequestID: e.RequestID, AuthChallengeResponse: answer})
}

func mergeHeaders(sent network.Headers, own map[string]string, mainPage bool) []*cdpfetch.HeaderEntry {
	replaces := func(name string) bool { return mainPage || strings.EqualFold(name, "User-Agent") }
	var out []*cdpfetch.HeaderEntry
	for _, name := range slices.Sorted(maps.Keys(sent)) {
		value, _ := sent[name].(string)
		if strings.EqualFold(name, "Cookie") || !hasHeader(own, name) || !replaces(name) {
			out = append(out, &cdpfetch.HeaderEntry{Name: name, Value: value})
		}
	}
	for _, name := range slices.Sorted(maps.Keys(own)) {
		if strings.EqualFold(name, "Host") || strings.EqualFold(name, "Cookie") {
			continue
		}
		if replaces(name) || !hasHeader(sent, name) {
			out = append(out, &cdpfetch.HeaderEntry{Name: name, Value: own[name]})
		}
	}
	return out
}

func hasHeader[V any](headers map[string]V, name string) bool {
	for key := range headers {
		if strings.EqualFold(key, name) {
			return true
		}
	}
	return false
}
