package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"syscall"
)

const importPath = "/api/v1/import/prometheus"

type pusher struct {
	http     *http.Client
	url      string
	username string
	password string
}

func newPusher(getenv func(string) string) (*pusher, error) {
	target := strings.TrimSpace(getenv("METRICS_IMPORT_URL"))
	if target == "" {
		return nil, errors.New("METRICS_IMPORT_URL is not set")
	}
	parsed, err := url.Parse(target)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "https" && parsed.Scheme != "http") {
		return nil, errors.New("METRICS_IMPORT_URL is not an http(s) URL")
	}
	if !strings.HasSuffix(parsed.Path, importPath) {
		return nil, errors.New("METRICS_IMPORT_URL must end in " + importPath)
	}
	username, password := strings.TrimSpace(getenv("METRICS_USERNAME")), strings.TrimSpace(getenv("METRICS_PASSWORD"))
	if (username == "") != (password == "") {
		return nil, errors.New("set both METRICS_USERNAME and METRICS_PASSWORD, or neither")
	}
	if username != "" && parsed.Scheme == "http" && !isLoopback(parsed.Hostname()) {
		return nil, errors.New("METRICS_IMPORT_URL must use https when a login is set")
	}
	return &pusher{
		http: &http.Client{
			Timeout:       requestTimeout,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		url:      target,
		username: username,
		password: password,
	}, nil
}

func isLoopback(host string) bool {
	ip := net.ParseIP(host)
	return host == "localhost" || (ip != nil && ip.IsLoopback())
}

func (p *pusher) push(ctx context.Context, metrics string) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, p.url, strings.NewReader(metrics))
	if err != nil {
		return errors.New("METRICS_IMPORT_URL is not a valid URL")
	}
	request.Header.Set("Content-Type", "text/plain")
	if p.username != "" {
		request.SetBasicAuth(p.username, p.password)
	}
	response, err := p.http.Do(request)
	if err != nil {
		return errors.New(connectionProblem(err))
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusNoContent {
		return fmt.Errorf("the metrics server answered %d %s, want 204", response.StatusCode, http.StatusText(response.StatusCode))
	}
	return nil
}

func connectionProblem(err error) string {
	var dnsError *net.DNSError
	var netError net.Error
	switch {
	case errors.Is(err, context.Canceled):
		return "cancelled"
	case errors.As(err, &netError) && netError.Timeout():
		return "the metrics server timed out"
	case errors.As(err, &dnsError):
		return "the metrics server's name could not be resolved"
	case errors.Is(err, syscall.ECONNREFUSED):
		return "the metrics server refused the connection"
	default:
		return "could not connect to the metrics server"
	}
}
