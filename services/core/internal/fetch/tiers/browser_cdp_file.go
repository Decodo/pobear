package tiers

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strconv"

	"github.com/chromedp/cdproto/cdp"
	cdpfetch "github.com/chromedp/cdproto/fetch"
)

type openedFile struct {
	loader string
	url    string
	status int
	header http.Header

	read chan struct{}
	body []byte
	err  error
}

func (c *requestControl) openFile(e *cdpfetch.EventRequestPaused) *openedFile {
	header := http.Header{}
	for _, h := range e.ResponseHeaders {
		header.Add(h.Name, h.Value)
	}
	if !c.isMainPage(e) || e.ResponseErrorReason != "" || header.Get("Location") != "" || !isFile(header) {
		return nil
	}
	f := &openedFile{
		loader: string(e.NetworkID), url: e.Request.URL,
		status: int(e.ResponseStatusCode), header: header,
		read: make(chan struct{}),
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.opened = f
	return f
}

func isFile(header http.Header) bool {
	if mediaType(header.Get("Content-Disposition")) == "attachment" {
		return true
	}
	switch mediaType(header.Get("Content-Type")) {
	case "", "text/html", "application/xhtml+xml":
		return false
	}
	return true
}

func (c *requestControl) continueResponse(e *cdpfetch.EventRequestPaused, f *openedFile) {
	if f != nil {
		result, err := cdp.Call(c.tabCtx, c.target, cdpfetch.GetResponseBody, cdpfetch.GetResponseBodyParams{RequestID: e.RequestID})
		f.body, f.err = bodyAsUTF8(result.Body, f.header.Get("Content-Type")), err
		if err == nil && cutOff(result.Body, f.header) {
			f.err = fmt.Errorf("tiers: the connection closed before the whole file arrived: %w", io.ErrUnexpectedEOF)
		}
		close(f.read)
	}
	_, _ = cdp.Call(c.tabCtx, c.target, cdpfetch.ContinueRequest, cdpfetch.ContinueRequestParams{RequestID: e.RequestID})
}

func cutOff(raw []byte, header http.Header) bool {
	size, err := strconv.ParseInt(header.Get("Content-Length"), 10, 64)
	return err == nil && header.Get("Content-Encoding") == "" && int64(len(raw)) < size
}

func (c *requestControl) file() *openedFile {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.opened
}

func (c *requestControl) waitFile(ctx context.Context) (*openedFile, error) {
	f := c.file()
	if f == nil {
		return nil, nil
	}
	select {
	case <-f.read:
		return f, f.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (f *openedFile) shownIn(frame *cdp.Frame) bool {
	return f.loader == string(frame.LoaderID) || frame.URL == "about:blank" || frame.URL == ""
}

func (f *openedFile) snapshot() Snapshot {
	if f == nil {
		return Snapshot{}
	}
	return Snapshot{Status: f.status, FinalURL: f.url, Header: f.header, Body: f.body, IsFile: true}
}
