package tiers

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Decodo/pobear/pkg/fault"
	"github.com/Decodo/pobear/pkg/jobspec"
)

type fakeDriver struct {
	startTakes time.Duration
	loadTakes  time.Duration
	snaps      []Snapshot
	openErr    error
	openHangs  bool
	hangsAfter int
	failsAfter int
	req        PageRequest
	page       *fakePage
}

func (d *fakeDriver) Check(context.Context) error { return nil }

func (d *fakeDriver) Start(ctx context.Context) error {
	if !sleepCtx(ctx, d.startTakes) {
		return ctx.Err()
	}
	return nil
}

func (d *fakeDriver) Open(ctx context.Context, req PageRequest) (Page, error) {
	d.req = req
	if d.openHangs {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	if !sleepCtx(ctx, d.loadTakes) {
		return nil, ctx.Err()
	}
	if d.openErr != nil {
		return nil, d.openErr
	}
	d.page = &fakePage{driver: d}
	return d.page, nil
}

func (d *fakeDriver) Close() error { return nil }

type fakePage struct {
	driver *fakeDriver
	taken  int
	closed bool
}

func (p *fakePage) Snapshot(ctx context.Context) (Snapshot, error) {
	d := p.driver
	if d.hangsAfter > 0 && p.taken == d.hangsAfter {
		<-ctx.Done()
		return Snapshot{}, ctx.Err()
	}
	if d.failsAfter > 0 && p.taken == d.failsAfter {
		return Snapshot{}, errors.New("tab crashed")
	}
	s := d.snaps[min(p.taken, len(d.snaps)-1)]
	p.taken++
	return s, nil
}

func (p *fakePage) Close() error {
	p.closed = true
	return nil
}

func TestBrowserFetch(t *testing.T) {
	const url = "https://example.test/article"
	article := Snapshot{
		Status:   200,
		FinalURL: url + "?final",
		Header:   http.Header{"Content-Type": {"text/html"}},
		Body:     []byte("<html><body><p>A normal article page, with a few sentences of visible text. Long enough to pass.</p></body></html>"),
	}
	challenge := Snapshot{
		Status: 403,
		Header: http.Header{"Cf-Mitigated": {"challenge"}},
		Body:   []byte("<html><body>Just a moment...</body></html>"),
	}
	denied := Snapshot{Status: 403, Body: []byte("<html><body>Access denied</body></html>")}

	shell := Snapshot{Status: 200, Header: http.Header{"Content-Type": {"text/html"}}, Body: []byte("<html><body>Loading</body></html>")}
	cookieShell := Snapshot{Status: 200, Header: http.Header{"Content-Type": {"text/html"}, "Set-Cookie": {"_abck=x"}}, Body: shell.Body}
	cookieDenied := Snapshot{Status: 403, Header: http.Header{"Set-Cookie": {"_abck=x"}}, Body: denied.Body}
	noPrice := Snapshot{Status: 200, Header: article.Header, Body: []byte("<html><body><p>A normal product page, with plenty of visible text but no price on it yet.</p></body></html>")}
	missing := Snapshot{Status: 404, Header: article.Header, Body: noPrice.Body}

	tests := []struct {
		name          string
		driver        *fakeDriver
		expect        string
		timeout       string
		wantKind      fault.Kind
		wantReason    string
		wantNoResult  bool
		wantSnapshots int
		wantElapsed   time.Duration
	}{
		{name: "page is fine at once", driver: &fakeDriver{snaps: []Snapshot{article}}, wantSnapshots: 1},
		{name: "challenge clears on the third snapshot", driver: &fakeDriver{snaps: []Snapshot{challenge, challenge, article}}, wantSnapshots: 3, wantElapsed: 2 * time.Second},
		{name: "challenge never clears", driver: &fakeDriver{snaps: []Snapshot{challenge}}, wantKind: fault.Blocked, wantReason: "challenge-header:cloudflare", wantSnapshots: 16, wantElapsed: 15 * time.Second},
		{name: "plain 403 is not rechecked", driver: &fakeDriver{snaps: []Snapshot{denied}}, wantKind: fault.Blocked, wantReason: "status-403", wantSnapshots: 1},
		{name: "timeout between snapshots keeps the block reason", driver: &fakeDriver{snaps: []Snapshot{challenge}}, timeout: "3500ms", wantKind: fault.Blocked, wantReason: "challenge-header:cloudflare", wantSnapshots: 4, wantElapsed: 3500 * time.Millisecond},
		{name: "timeout during a snapshot keeps the block reason", driver: &fakeDriver{snaps: []Snapshot{challenge}, hangsAfter: 1}, timeout: "5s", wantKind: fault.Blocked, wantReason: "challenge-header:cloudflare", wantSnapshots: 1, wantElapsed: 5 * time.Second},
		{name: "page failing after a challenge is a network fault", driver: &fakeDriver{snaps: []Snapshot{challenge}, failsAfter: 1}, wantKind: fault.Network, wantNoResult: true, wantSnapshots: 1, wantElapsed: time.Second},
		{name: "expected element appears late", driver: &fakeDriver{snaps: []Snapshot{noPrice, noPrice, noPrice, article}}, expect: "p:contains('article')", timeout: "30s", wantSnapshots: 4, wantElapsed: 3 * time.Second},
		{name: "expected element is there at once", driver: &fakeDriver{snaps: []Snapshot{article}}, expect: "p", timeout: "30s", wantSnapshots: 1},
		{name: "expected element never appears", driver: &fakeDriver{snaps: []Snapshot{noPrice}}, expect: ".price", timeout: "29500ms", wantKind: fault.Blocked, wantReason: "expect", wantSnapshots: 30, wantElapsed: 29500 * time.Millisecond},
		{name: "expected element after a challenge", driver: &fakeDriver{snaps: []Snapshot{challenge, noPrice, article}}, expect: "p:contains('article')", timeout: "30s", wantSnapshots: 3, wantElapsed: 2 * time.Second},
		{name: "expect doesn't wait on an error page", driver: &fakeDriver{snaps: []Snapshot{missing}}, expect: ".price", timeout: "30s", wantKind: fault.HTTP, wantReason: "status-404", wantSnapshots: 1},
		{name: "near-empty page fills in", driver: &fakeDriver{snaps: []Snapshot{shell, shell, article}}, wantSnapshots: 3, wantElapsed: 2 * time.Second},
		{name: "near-empty page with a vendor cookie fills in", driver: &fakeDriver{snaps: []Snapshot{cookieShell, article}}, wantSnapshots: 2, wantElapsed: time.Second},
		{name: "page stays near-empty", driver: &fakeDriver{snaps: []Snapshot{shell}}, timeout: "30s", wantKind: fault.Blocked, wantReason: "empty-page", wantSnapshots: 16, wantElapsed: 15 * time.Second},
		{name: "403 with a vendor cookie is not rechecked", driver: &fakeDriver{snaps: []Snapshot{cookieDenied}}, wantKind: fault.Blocked, wantReason: "vendor-cookie:akamai", wantSnapshots: 1},
		{name: "start-up doesn't use the page timeout", driver: &fakeDriver{startTakes: 40 * time.Second, snaps: []Snapshot{article}}, timeout: "10s", wantSnapshots: 1, wantElapsed: 40 * time.Second},
		{name: "open error is a network fault", driver: &fakeDriver{openErr: errors.New("connection refused")}, wantKind: fault.Network, wantNoResult: true},
		{name: "open past the timeout is a timeout", driver: &fakeDriver{openHangs: true}, timeout: "20s", wantKind: fault.Timeout, wantNoResult: true, wantElapsed: 20 * time.Second},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				b := &Browser{Driver: tt.driver}
				start := time.Now()

				result, kind, err := b.Fetch(context.Background(), jobspec.Fetch{Timeout: tt.timeout, Expect: tt.expect}, url)

				if elapsed := time.Since(start); elapsed != tt.wantElapsed {
					t.Errorf("took %s, want %s", elapsed, tt.wantElapsed)
				}
				if kind != tt.wantKind {
					t.Fatalf("kind %q (err %v), want %q", kind, err, tt.wantKind)
				}
				if (err != nil) != (tt.wantKind != "") {
					t.Errorf("err %v with kind %q", err, kind)
				}
				if tt.driver.req.URL != url {
					t.Errorf("driver opened %q, want %q", tt.driver.req.URL, url)
				}
				if page := tt.driver.page; page != nil {
					if page.taken != tt.wantSnapshots {
						t.Errorf("%d snapshots, want %d", page.taken, tt.wantSnapshots)
					}
					if !page.closed {
						t.Error("page not closed")
					}
				}
				if tt.wantNoResult {
					if result != nil {
						t.Errorf("result %+v, want none", result)
					}
					return
				}
				if result.Reason != tt.wantReason {
					t.Errorf("reason %q, want %q", result.Reason, tt.wantReason)
				}
				if kind == "" && (result.FinalURL != article.FinalURL || result.Status != 200 || string(result.Body) != string(article.Body)) {
					t.Errorf("result %+v doesn't match the snapshot", result)
				}
			})
		})
	}
}

type pageDriver struct{ loadTakes time.Duration }

func (d pageDriver) Check(context.Context) error { return nil }

func (d pageDriver) Start(context.Context) error { return nil }
func (d pageDriver) Close() error                { return nil }
func (d pageDriver) Open(ctx context.Context, req PageRequest) (Page, error) {
	return (&fakeDriver{loadTakes: d.loadTakes, snaps: []Snapshot{{Status: 204}}}).Open(ctx, req)
}

func TestBrowserWaitsForASlotBeforeThePageTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := NewBrowser(pageDriver{loadTakes: 8 * time.Second}, 2)
		start := time.Now()
		waits := make([]time.Duration, 6)
		var wg sync.WaitGroup
		for i := range waits {
			wg.Go(func() {
				ctx := WithWaitRecorder(context.Background(), &waits[i])
				if _, kind, err := b.Fetch(ctx, jobspec.Fetch{Timeout: "10s"}, "https://example.test/"); kind != "" || err != nil {
					t.Errorf("page %d: kind %q, err %v", i, kind, err)
				}
			})
		}
		wg.Wait()

		if elapsed := time.Since(start); elapsed != 24*time.Second {
			t.Errorf("6 pages in 2 slots took %s, want 24s", elapsed)
		}
		slices.Sort(waits)
		if want := []time.Duration{0, 0, 8 * time.Second, 8 * time.Second, 16 * time.Second, 16 * time.Second}; !slices.Equal(waits, want) {
			t.Errorf("recorded waits %v, want %v", waits, want)
		}
	})
}
