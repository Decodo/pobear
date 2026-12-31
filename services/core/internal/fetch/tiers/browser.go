package tiers

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/Decodo/pobear/pkg/fault"
	"github.com/Decodo/pobear/pkg/jobspec"
)

const (
	browserContentWait = 15 * time.Second
	browserRecheck     = time.Second
)

var errDriverClosed = errors.New("tiers: browser is closed")

type Driver interface {
	Check(ctx context.Context) error
	Start(ctx context.Context) error
	Open(ctx context.Context, req PageRequest) (Page, error)
	Close() error
}

type Page interface {
	Snapshot(ctx context.Context) (Snapshot, error)
	Close() error
}

type PageRequest struct {
	URL           string
	Headers       map[string]string
	AllowRedirect func(url string) bool
}

type Snapshot struct {
	Status   int
	FinalURL string
	Header   http.Header
	Body     []byte
	IsFile   bool
}

type Browser struct {
	Driver         Driver
	WrapStartError func(error) error
	slots          chan struct{}
}

func NewBrowser(driver Driver, concurrency int) *Browser {
	b := &Browser{Driver: driver}
	if concurrency > 0 {
		b.slots = make(chan struct{}, concurrency)
	}
	return b
}

func (b *Browser) Close() error {
	return b.Driver.Close()
}

func (b *Browser) Fetch(ctx context.Context, cfg jobspec.Fetch, url string) (*Result, fault.Kind, error) {
	if err := b.Driver.Start(ctx); err != nil {
		kind := browserFault(ctx, err)
		if b.WrapStartError != nil && ctx.Err() == nil {
			err = b.WrapStartError(err)
		}
		return nil, kind, notSent(err)
	}
	release, err := b.acquire(ctx)
	if err != nil {
		return nil, browserFault(ctx, err), notSent(err)
	}
	defer release()

	if d, err := time.ParseDuration(cfg.Timeout); err == nil && d > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, d)
		defer cancel()
	}

	page, err := b.Driver.Open(ctx, PageRequest{URL: url, Headers: cfg.Headers, AllowRedirect: redirectPolicyFrom(ctx)})
	if err != nil {
		return nil, browserFault(ctx, err), err
	}
	defer page.Close()

	var result *Result
	var kind fault.Kind
	var classifyErr error
	opened := time.Now()
	for {
		snap, err := page.Snapshot(ctx)
		if err != nil {
			snapshotKind := browserFault(ctx, err)
			if result != nil && snapshotKind == fault.Timeout {
				return result, kind, classifyErr
			}
			return nil, snapshotKind, err
		}

		result = &Result{Status: snap.Status, Body: snap.Body, FinalURL: snap.FinalURL}
		kind, result.Reason, classifyErr = classifyResponse(snap.Status, snap.Header, false, cfg.Expect, snap.Body)
		if snap.IsFile || !worthRechecking(kind, result, time.Since(opened)) || !sleepCtx(ctx, browserRecheck) {
			return result, kind, classifyErr
		}
	}
}

func (b *Browser) acquire(ctx context.Context) (release func(), err error) {
	if b.slots == nil {
		return func() {}, nil
	}
	start := time.Now()
	select {
	case b.slots <- struct{}{}:
		RecordWait(ctx, time.Since(start))
		return func() { <-b.slots }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func worthRechecking(kind fault.Kind, result *Result, waited time.Duration) bool {
	if kind != fault.Blocked {
		return false
	}
	if result.Reason == "expect" {
		return true
	}
	if waited >= browserContentWait {
		return false
	}
	challenge := strings.HasPrefix(result.Reason, "challenge-header:") || strings.HasPrefix(result.Reason, "block-page:")
	nearEmpty := result.Reason == "empty-page" ||
		(result.Status == http.StatusOK && strings.HasPrefix(result.Reason, "vendor-cookie:"))
	return challenge || nearEmpty
}

type browserError struct {
	kind fault.Kind
	msg  string
}

func (e *browserError) Error() string { return e.msg }

func browserFault(ctx context.Context, err error) fault.Kind {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return fault.Timeout
	}
	if be, ok := errors.AsType[*browserError](err); ok {
		return be.kind
	}
	return transportFault(err)
}

func sleepCtx(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}

type starter struct {
	once  sync.Once
	ready chan struct{}
	abort context.CancelFunc
	err   error
}

func (s *starter) start(ctx context.Context, launch func(ctx context.Context) error) error {
	s.once.Do(func() {
		s.ready = make(chan struct{})
		var launchCtx context.Context
		launchCtx, s.abort = context.WithCancel(context.Background())
		go func() {
			defer close(s.ready)
			s.err = launch(launchCtx)
		}()
	})
	select {
	case <-s.ready:
		return s.err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *starter) close() {
	s.once.Do(func() {
		s.ready = make(chan struct{})
		s.err = errDriverClosed
		close(s.ready)
	})
	if s.abort != nil {
		s.abort()
	}
	<-s.ready
}
