package tiers

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	neturl "net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Decodo/pobear/pkg/fault"
)

const (
	execStartTimeout = 60 * time.Second
	execCloseGrace   = 3 * time.Second
	execOutputGrace  = time.Second
	execStderrTail   = 2048
	execBadLineLimit = 200
)

var _ Driver = (*ExecDriver)(nil)

type ExecDriver struct {
	Command  []string
	Env      map[string]string
	Settings map[string]any
	Dir      string
	Proxy    string

	starter  starter
	stopOnce sync.Once
	cmd      *exec.Cmd
	tree     processTree
	stdin    io.WriteCloser
	stderr   *tailBuffer
	done     chan struct{}
	exitErr  error

	writeMu sync.Mutex
	mu      sync.Mutex
	nextID  int
	pending map[int]chan execReply
}

type execRequest struct {
	ID        int               `json:"id"`
	Op        string            `json:"op"`
	Settings  map[string]any    `json:"settings,omitempty"`
	Proxy     string            `json:"proxy,omitempty"`
	URL       string            `json:"url,omitempty"`
	Headers   map[string]string `json:"headers,omitempty"`
	TimeoutMs int64             `json:"timeoutMs,omitempty"`
	Page      string            `json:"page,omitempty"`
}

type execReply struct {
	ID      int               `json:"id"`
	Page    string            `json:"page"`
	Status  int               `json:"status"`
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers"`
	HTML    string            `json:"html"`
	Error   *execError        `json:"error"`
}

type execError struct {
	Kind    string `json:"kind"`
	Message string `json:"message"`
}

func (r execReply) snapshot() Snapshot {
	header := http.Header{}
	for name, value := range r.Headers {
		for line := range strings.SplitSeq(value, "\n") {
			header.Add(name, line)
		}
	}
	return Snapshot{Status: r.Status, FinalURL: r.URL, Header: header, Body: []byte(r.HTML)}
}

func (d *ExecDriver) Start(ctx context.Context) error {
	return d.starter.start(ctx, d.launch)
}

func (d *ExecDriver) Check(context.Context) error {
	_, err := d.findCommand()
	return err
}

func (d *ExecDriver) findCommand() (string, error) {
	name := d.Command[0]
	if d.Dir != "" && !filepath.IsAbs(name) && strings.ContainsAny(name, `/`+string(filepath.Separator)) {
		name = filepath.Join(d.Dir, name)
	}
	path, err := exec.LookPath(name)
	switch {
	case err == nil:
		return path, nil
	case errors.Is(err, exec.ErrNotFound), errors.Is(err, fs.ErrNotExist):
		return "", d.failure(fault.Network, fmt.Sprintf("command %q not found; check `command:` in the browser's manifest", name))
	case errors.Is(err, fs.ErrPermission):
		return "", d.failure(fault.Network, fmt.Sprintf("command %q is not an executable file; check `command:` in the browser's manifest", name))
	default:
		return "", d.failure(fault.Network, err.Error())
	}
}

func (d *ExecDriver) launch(ctx context.Context) error {
	path, err := d.findCommand()
	if err != nil {
		return err
	}
	cmd := exec.Command(path, d.Command[1:]...) //nolint:gosec // running the command from the user's own manifest is the point
	cmd.Dir = d.Dir
	cmd.Env = append(os.Environ(), envList(d.Env)...)
	cmd.WaitDelay = execOutputGrace
	d.stderr = &tailBuffer{}
	cmd.Stderr = d.stderr
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	replies, stdout := io.Pipe()
	cmd.Stdout = stdout
	if err := d.tree.start(cmd); err != nil {
		return fmt.Errorf("tiers: start browser adapter: %w", err)
	}
	d.cmd, d.stdin = cmd, stdin
	d.done = make(chan struct{})
	d.pending = map[int]chan execReply{}
	exited := make(chan error, 1)
	go func() {
		err := cmd.Wait()
		_ = stdout.Close()
		exited <- err
	}()
	go d.readReplies(replies, exited)

	initCtx, cancel := context.WithTimeout(ctx, execStartTimeout)
	defer cancel()
	if _, err := d.call(initCtx, execRequest{Op: "init", Settings: d.Settings, Proxy: d.Proxy}); err != nil {
		if ctx.Err() == nil && errors.Is(err, context.DeadlineExceeded) {
			err = &browserError{kind: fault.Network, msg: fmt.Sprintf("tiers: browser adapter: no reply to init within %s", execStartTimeout)}
		}
		d.shutdown()
		return err
	}
	return nil
}

func (d *ExecDriver) Close() error {
	d.starter.close()
	if d.cmd != nil {
		d.shutdown()
	}
	return nil
}

func (d *ExecDriver) shutdown() {
	d.stopOnce.Do(func() {
		_ = d.stdin.Close()
		d.exitsWithin(execCloseGrace)
		d.tree.kill()
		d.exitsWithin(execCloseGrace)
	})
}

func (d *ExecDriver) exitsWithin(limit time.Duration) bool {
	select {
	case <-d.done:
		return true
	case <-time.After(limit):
		return false
	}
}

func (d *ExecDriver) readReplies(replies *io.PipeReader, exited <-chan error) {
	defer close(d.done)
	problem := "exited"
	lines := bufio.NewReader(replies)
	for {
		line, err := lines.ReadBytes('\n')
		line = bytes.TrimSpace(line)
		if len(line) > 0 {
			var r execReply
			if json.Unmarshal(line, &r) != nil {
				problem = fmt.Sprintf("printed something that isn't a reply: %q; stdout is only for replies, so send other output to stderr", line[:min(len(line), execBadLineLimit)])
				d.tree.kill()
				break
			}
			d.deliver(r)
		}
		if err != nil {
			break
		}
	}

	_ = replies.Close()
	err := <-exited
	d.tree.kill()
	if err != nil && !errors.Is(err, exec.ErrWaitDelay) && problem == "exited" {
		problem += fmt.Sprintf(" (%v)", err)
	}
	if tail := strings.TrimSpace(d.stderr.String()); tail != "" {
		problem += "; its last output: " + tail
	}
	d.exitErr = d.failure(fault.Network, problem)
}

func (d *ExecDriver) deliver(r execReply) {
	d.mu.Lock()
	ch := d.pending[r.ID]
	delete(d.pending, r.ID)
	d.mu.Unlock()
	if ch != nil {
		ch <- r
	}
}

func (d *ExecDriver) failure(kind fault.Kind, msg string) error {
	return &browserError{kind: kind, msg: "tiers: browser adapter: " + hideProxyLogin(d.Proxy, msg)}
}

func (d *ExecDriver) call(ctx context.Context, req execRequest) (execReply, error) {
	ch, err := d.send(req)
	if err != nil {
		return execReply{}, err
	}
	return d.wait(ctx, ch)
}

func (d *ExecDriver) send(req execRequest) (<-chan execReply, error) {
	ch := make(chan execReply, 1)
	d.mu.Lock()
	d.nextID++
	req.ID = d.nextID
	d.pending[req.ID] = ch
	d.mu.Unlock()

	line, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	d.writeMu.Lock()
	_, err = d.stdin.Write(append(line, '\n'))
	d.writeMu.Unlock()
	if err != nil {
		if d.exitsWithin(execCloseGrace) {
			return nil, d.exitErr
		}
		return nil, d.failure(fault.Network, err.Error())
	}
	return ch, nil
}

func (d *ExecDriver) wait(ctx context.Context, ch <-chan execReply) (execReply, error) {
	select {
	case r := <-ch:
		return r, d.replyErr(r)
	case <-ctx.Done():
		return execReply{}, ctx.Err()
	case <-d.done:
	}
	select {
	case r := <-ch:
		return r, d.replyErr(r)
	default:
		return execReply{}, d.exitErr
	}
}

func (d *ExecDriver) replyErr(r execReply) error {
	if r.Error == nil {
		return nil
	}
	kind := fault.Network
	switch r.Error.Kind {
	case "timeout":
		kind = fault.Timeout
	case "auth":
		kind = fault.Auth
	}
	return d.failure(kind, r.Error.Message)
}

func (d *ExecDriver) Open(ctx context.Context, req PageRequest) (Page, error) {
	open := execRequest{Op: "open", URL: req.URL, Headers: req.Headers}
	if deadline, ok := ctx.Deadline(); ok {
		open.TimeoutMs = max(time.Until(deadline).Milliseconds(), 1)
	}
	ch, err := d.send(open)
	if err != nil {
		return nil, err
	}
	r, err := d.wait(ctx, ch)
	if err != nil {
		if ctx.Err() != nil {
			go d.closeLatePage(context.WithoutCancel(ctx), ch)
		}
		return nil, err
	}
	if r.Page == "" {
		return nil, d.failure(fault.Network, "the reply to open has no page id")
	}
	first := r.snapshot()
	return &execPage{driver: d, id: r.Page, first: &first}, nil
}

func (d *ExecDriver) closeLatePage(ctx context.Context, ch <-chan execReply) {
	if r, err := d.wait(ctx, ch); err == nil && r.Page != "" {
		_, _ = d.send(execRequest{Op: "close", Page: r.Page})
	}
}

type execPage struct {
	driver *ExecDriver
	id     string
	first  *Snapshot
}

func (p *execPage) Snapshot(ctx context.Context) (Snapshot, error) {
	state := p.first
	p.first = nil
	if state == nil {
		r, err := p.driver.call(ctx, execRequest{Op: "snapshot", Page: p.id})
		if err != nil {
			return Snapshot{}, err
		}
		state = new(r.snapshot())
	}
	if state.FinalURL == "" {
		return Snapshot{}, p.driver.failure(fault.Network, "the page's state has no url")
	}
	return *state, nil
}

func (p *execPage) Close() error {
	ctx, cancel := context.WithTimeout(context.Background(), execCloseGrace)
	defer cancel()
	_, err := p.driver.call(ctx, execRequest{Op: "close", Page: p.id})
	return err
}

func hideProxyLogin(proxy, msg string) string {
	u, err := neturl.Parse(proxy)
	if err != nil || u.User == nil {
		return msg
	}
	msg = strings.ReplaceAll(msg, u.User.String()+"@", "***@")
	if password, ok := u.User.Password(); ok && password != "" {
		msg = strings.ReplaceAll(msg, password, "***")
	}
	return msg
}

type tailBuffer struct {
	mu  sync.Mutex
	buf []byte
}

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, p...)
	if over := len(t.buf) - execStderrTail; over > 0 {
		t.buf = append([]byte(nil), t.buf[over:]...)
	}
	return len(p), nil
}

func (t *tailBuffer) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return string(t.buf)
}
