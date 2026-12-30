package tiers

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"maps"
	"net/http"
	neturl "net/url"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/chromedp/cdproto/browser"
	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/chromedp"

	"github.com/Decodo/pobear/pkg/fault"
)

const (
	browserLoadCap        = 25 * time.Second
	browserQuiet          = 500 * time.Millisecond
	browserSettle         = 2500 * time.Millisecond
	browserAnswerCap      = 10 * time.Second
	browserPoll           = 100 * time.Millisecond
	browserVersionTimeout = 5 * time.Second
)

//go:embed browser_page.js
var pageHTMLJS string

const userAgentDataJS = `navigator.userAgentData.getHighEntropyValues(
	["platform","platformVersion","architecture","bitness","model","fullVersionList","wow64","formFactors"])`

var _ Driver = (*CDPDriver)(nil)

type CDPDriver struct {
	Executable       string
	Args             []string
	Env              map[string]string
	UserAgentReplace map[string]string
	Proxy            string

	starter    starter
	browserCtx context.Context
	stop       context.CancelFunc
	proxyUser  *neturl.Userinfo
	userAgent  *emulation.SetUserAgentOverrideParams
}

func (d *CDPDriver) Start(ctx context.Context) error {
	return d.starter.start(ctx, d.launch)
}

func (d *CDPDriver) launch(ctx context.Context) error {
	executable := d.Executable
	if executable == "" {
		var err error
		if executable, err = findChrome(); err != nil {
			return err
		}
	} else if err := rejectFirefox(ctx, executable); err != nil {
		return err
	}
	opts := append(d.options(), chromedp.ExecPath(executable))
	if d.Proxy != "" {
		server, user, err := chromeProxy(d.Proxy)
		if err != nil {
			return err
		}
		d.proxyUser = user
		opts = append(opts, chromedp.ProxyServer(server), chromedp.Flag("proxy-bypass-list", "<-loopback>"))
	}
	allocCtx, cancelAlloc := chromedp.NewExecAllocator(ctx, opts...)
	browserCtx, cancelBrowser := chromedp.NewContext(allocCtx)
	stop := func() {
		cancelBrowser()
		cancelAlloc()
	}
	if err := chromedp.Do(browserCtx); err != nil {
		stop()
		return fmt.Errorf("tiers: start browser: %w", err)
	}
	denied := browser.SetDownloadBehaviorParams{Behavior: browser.SetDownloadBehaviorBehaviorDeny}
	if err := call(browserCtx, browser.SetDownloadBehavior, denied); err != nil {
		stop()
		return fmt.Errorf("tiers: turn off downloads in the browser: %w", err)
	}
	if len(d.UserAgentReplace) > 0 {
		override, err := userAgentOverride(browserCtx, d.UserAgentReplace)
		if err != nil {
			stop()
			return fmt.Errorf("tiers: read the browser's User-Agent: %w", err)
		}
		d.userAgent = override
	}
	d.browserCtx, d.stop = browserCtx, stop
	return nil
}

func (d *CDPDriver) options() []chromedp.ExecAllocatorOption {
	opts := []chromedp.ExecAllocatorOption{
		chromedp.NoFirstRun,
		chromedp.NoDefaultBrowserCheck,
		chromedp.Flag("disable-background-networking", true),
		chromedp.Flag("disable-component-update", true),
		chromedp.WindowSize(1280, 720),
		chromedp.Headless,
	}
	for _, arg := range d.Args {
		name, value, hasValue := strings.Cut(strings.TrimPrefix(arg, "--"), "=")
		if hasValue {
			opts = append(opts, chromedp.Flag(name, value))
		} else {
			opts = append(opts, chromedp.Flag(name, true))
		}
	}
	if len(d.Env) > 0 {
		opts = append(opts, chromedp.Env(envList(d.Env)...))
	}
	return opts
}

func (d *CDPDriver) Close() error {
	d.starter.close()
	if d.stop != nil {
		d.stop()
	}
	return nil
}

func (d *CDPDriver) Open(ctx context.Context, req PageRequest) (Page, error) {
	tabCtx, closeTab := chromedp.NewContext(d.browserCtx, chromedp.WithRuntimeDisabled())
	p := &cdpPage{
		tabCtx:   tabCtx,
		closeTab: closeTab,
		activity: newTabActivity(),
	}
	if err := p.navigate(ctx, d, req); err != nil {
		closeTab()
		return nil, err
	}
	return p, nil
}

type cdpPage struct {
	tabCtx   context.Context
	closeTab context.CancelFunc
	activity *tabActivity
	requests *requestControl
}

func (p *cdpPage) navigate(ctx context.Context, d *CDPDriver, req PageRequest) error {
	keepTab := context.AfterFunc(ctx, p.closeTab)
	err := chromedp.Do(p.tabCtx)
	keepTab()
	if err != nil {
		return callerErr(ctx, err)
	}
	if err := chromedp.Listen(p.tabCtx, p.activity.observe); err != nil {
		return err
	}
	if err := chromedp.Listen(p.tabCtx, p.answerDialog); err != nil {
		return err
	}

	opCtx, done := p.bind(ctx)
	defer done()
	if d.userAgent != nil {
		if err := call(opCtx, emulation.SetUserAgentOverride, *d.userAgent); err != nil {
			return callerErr(ctx, err)
		}
	}
	if p.requests, err = newRequestControl(p.tabCtx, req, d.proxyUser); err != nil {
		return err
	}
	if err := p.requests.enable(opCtx); err != nil {
		return callerErr(ctx, err)
	}

	loadCtx, cancel := context.WithTimeout(opCtx, waitWithin(ctx, browserLoadCap))
	defer cancel()
	err = chromedp.Do(loadCtx, chromedp.Navigate(req.URL))
	if refused := p.requests.err(); refused != nil {
		return refused
	}
	if p.requests.file() != nil {
		return nil
	}
	if err != nil && strings.Contains(err.Error(), "ERR_INVALID_AUTH_CREDENTIALS") {
		asker := "the site"
		if d.Proxy != "" {
			asker = "the proxy or the site"
		}
		return &browserError{kind: fault.Auth, msg: "tiers: " + asker + " asks for a username and password"}
	}
	if err != nil && opCtx.Err() == nil && errors.Is(loadCtx.Err(), context.DeadlineExceeded) {
		return nil
	}
	return callerErr(ctx, err)
}

func (p *cdpPage) answerDialog(ev any) {
	if e, ok := ev.(*page.EventJavascriptDialogOpening); ok {
		go func() {
			_ = call(p.tabCtx, page.HandleJavaScriptDialog, page.HandleJavaScriptDialogParams{Accept: acceptsDialog(e.Type)})
		}()
	}
}

func acceptsDialog(kind page.DialogType) bool {
	return kind == page.DialogTypeAlert || kind == page.DialogTypeBeforeunload
}

func (p *cdpPage) Snapshot(ctx context.Context) (Snapshot, error) {
	opCtx, done := p.bind(ctx)
	defer done()

	if file, err := p.shownFile(opCtx); file != nil || err != nil {
		return file.snapshot(), callerErr(ctx, err)
	}
	p.activity.waitQuiet(opCtx, waitWithin(ctx, browserAnswerCap))
	if err := p.requests.err(); err != nil {
		return Snapshot{}, err
	}
	if file, err := p.shownFile(opCtx); file != nil || err != nil {
		return file.snapshot(), callerErr(ctx, err)
	}
	frame, err := mainFrame(opCtx)
	if err != nil {
		return Snapshot{}, callerErr(ctx, err)
	}
	status, header, ok := p.activity.document(frame.ID)
	if !ok {
		return Snapshot{}, errors.New("tiers: browser got no response for the page")
	}
	html, err := chromedp.Run(opCtx, chromedp.Evaluate[string](pageHTMLJS))
	if err != nil {
		return Snapshot{}, callerErr(ctx, err)
	}
	return Snapshot{
		Status:   status,
		FinalURL: frame.URL,
		Header:   header,
		Body:     []byte(html),
	}, nil
}

func (p *cdpPage) shownFile(ctx context.Context) (*openedFile, error) {
	file, err := p.requests.waitFile(ctx)
	if file == nil || err != nil {
		return nil, err
	}
	frame, err := mainFrame(ctx)
	if err != nil || !file.shownIn(frame) {
		return nil, err
	}
	return file, nil
}

func mainFrame(ctx context.Context) (*cdp.Frame, error) {
	tree, err := chromedp.Run(ctx, func(ctx context.Context, t *chromedp.Target) (page.GetFrameTreeResult, error) {
		return cdp.Call(ctx, t, page.GetFrameTree, cdp.Empty{})
	})
	if err != nil {
		return nil, err
	}
	return tree.FrameTree.Frame, nil
}

func (p *cdpPage) Close() error {
	p.closeTab()
	return nil
}

func (p *cdpPage) bind(ctx context.Context) (context.Context, func()) {
	opCtx, cancel := context.WithCancel(p.tabCtx)
	stop := context.AfterFunc(ctx, cancel)
	return opCtx, func() {
		stop()
		cancel()
	}
}

func call[P, R any](ctx context.Context, method cdp.Command[P, R], params P) error {
	return chromedp.Do(ctx, func(ctx context.Context, t *chromedp.Target) (chromedp.Void, error) {
		_, err := cdp.Call(ctx, t, method, params)
		return chromedp.Void{}, err
	})
}

func callerErr(ctx context.Context, err error) error {
	if err != nil && ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}

func waitWithin(ctx context.Context, limit time.Duration) time.Duration {
	if deadline, ok := ctx.Deadline(); ok {
		return min(limit, time.Until(deadline)*3/4)
	}
	return limit
}

func chromeProxy(raw string) (server string, user *neturl.Userinfo, err error) {
	u, err := neturl.Parse(raw)
	if err != nil {
		if ue, ok := errors.AsType[*neturl.Error](err); ok {
			err = ue.Err
		}
		return "", nil, fmt.Errorf("tiers: proxy URL: %w", err)
	}
	scheme := u.Scheme
	if scheme == "socks5h" {
		scheme = "socks5"
	}
	if scheme == "socks5" && u.User != nil {
		return "", nil, &browserError{kind: fault.Auth, msg: "tiers: Chrome can't log in to a SOCKS proxy; " +
			"use the proxy's http:// address, or a SOCKS proxy without a username and password"}
	}
	return scheme + "://" + u.Host, u.User, nil
}

func userAgentOverride(ctx context.Context, replace map[string]string) (*emulation.SetUserAgentOverrideParams, error) {
	if err := chromedp.Do(ctx, chromedp.Navigate("chrome://version")); err != nil {
		return nil, err
	}
	ua, err := chromedp.Run(ctx, chromedp.Evaluate[string]("navigator.userAgent"))
	if err != nil {
		return nil, err
	}
	platform, err := chromedp.Run(ctx, chromedp.Evaluate[string]("navigator.platform"))
	if err != nil {
		return nil, err
	}
	meta, err := chromedp.Run(ctx, chromedp.Evaluate[emulation.UserAgentMetadata](userAgentDataJS, chromedp.EvalAwaitPromise))
	if err != nil {
		return nil, err
	}
	for _, old := range slices.Sorted(maps.Keys(replace)) {
		ua = strings.ReplaceAll(ua, old, replace[old])
	}
	return &emulation.SetUserAgentOverrideParams{UserAgent: ua, Platform: platform, UserAgentMetadata: &meta}, nil
}

func rejectFirefox(ctx context.Context, executable string) error {
	if runtime.GOOS == "windows" {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, browserVersionTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, executable, "--version").Output()
	version := strings.TrimSpace(string(out))
	if err == nil && strings.HasPrefix(version, "Mozilla ") {
		return fmt.Errorf("tiers: %s is a Firefox-based browser (%s); pobear drives Chromium browsers directly, "+
			"so a Firefox-based one needs `command:` with an adapter script", executable, version)
	}
	return nil
}

func envList(env map[string]string) []string {
	out := make([]string, 0, len(env))
	for _, name := range slices.Sorted(maps.Keys(env)) {
		out = append(out, name+"="+env[name])
	}
	return out
}

type tabActivity struct {
	mu       sync.Mutex
	last     time.Time
	lastSlow time.Time
	pending  map[network.RequestID]time.Time
	docs     map[cdp.FrameID]*network.EventResponseReceived
	raw      map[network.RequestID]*network.EventResponseReceivedExtraInfo
}

func newTabActivity() *tabActivity {
	return &tabActivity{
		last:    time.Now(),
		pending: map[network.RequestID]time.Time{},
		docs:    map[cdp.FrameID]*network.EventResponseReceived{},
		raw:     map[network.RequestID]*network.EventResponseReceivedExtraInfo{},
	}
}

func (t *tabActivity) observe(ev any) {
	t.mu.Lock()
	defer t.mu.Unlock()
	switch e := ev.(type) {
	case *network.EventRequestWillBeSent:
		t.last = time.Now()
		if _, redirected := t.pending[e.RequestID]; !redirected && changesContent(e.Type) {
			t.pending[e.RequestID] = t.last
		}
	case *network.EventLoadingFinished:
		t.answered(e.RequestID)
	case *network.EventLoadingFailed:
		t.answered(e.RequestID)
	case *network.EventResponseReceived:
		t.last = time.Now()
		if e.Type == network.ResourceTypeDocument {
			t.docs[e.FrameID] = e
		}
	case *network.EventResponseReceivedExtraInfo:
		t.raw[e.RequestID] = e
	}
}

func changesContent(kind network.ResourceType) bool {
	switch kind {
	case network.ResourceTypeDocument, network.ResourceTypeScript, network.ResourceTypeXHR, network.ResourceTypeFetch:
		return true
	}
	return false
}

func (t *tabActivity) answered(id network.RequestID) {
	t.last = time.Now()
	if sent, ok := t.pending[id]; ok && t.last.Sub(sent) >= browserQuiet {
		t.lastSlow = t.last
	}
	delete(t.pending, id)
}

func (t *tabActivity) waitQuiet(ctx context.Context, limit time.Duration) {
	from := time.Now()
	for time.Since(from) < limit {
		quiet, slow := t.state()
		if quiet || (!slow && time.Since(from) >= browserSettle) || !sleepCtx(ctx, browserPoll) {
			return
		}
	}
}

func (t *tabActivity) state() (quiet, slow bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	quiet = time.Since(t.last) >= browserQuiet
	slow = time.Since(t.lastSlow) < 2*browserQuiet
	for _, sent := range t.pending {
		age := time.Since(sent)
		if age >= browserAnswerCap {
			continue
		}
		quiet = false
		slow = slow || age >= browserQuiet
	}
	return quiet, slow
}

func (t *tabActivity) document(frame cdp.FrameID) (status int, header http.Header, ok bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	doc, ok := t.docs[frame]
	if !ok {
		return 0, nil, false
	}
	header = cdpHeaders(doc.Response.Headers)
	if raw, ok := t.raw[doc.RequestID]; ok {
		if cookies := cdpHeaders(raw.Headers).Values("Set-Cookie"); len(cookies) > 0 {
			header["Set-Cookie"] = cookies
		}
	}
	return int(doc.Response.Status), header, true
}

func cdpHeaders(h network.Headers) http.Header {
	out := http.Header{}
	for name, v := range h {
		s, _ := v.(string)
		for line := range strings.SplitSeq(s, "\n") {
			out.Add(name, line)
		}
	}
	return out
}
