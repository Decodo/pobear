package telemetry

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/posthog/posthog-go"
)

const (
	eventName     = "pobear_run"
	uploadTimeout = 5 * time.Second
	flushTimeout  = time.Second
)

type Destination struct {
	Key      string
	Endpoint string
}

func (d Destination) deliver(transport http.RoundTripper, id string, properties map[string]any, finished func()) {
	defer finished()
	if transport == nil {
		transport = oneRequestTransport()
	}
	result := &deliveryResult{done: make(chan struct{})}
	client, err := posthog.NewWithConfig(d.Key, posthog.Config{
		Endpoint:           d.Endpoint,
		Transport:          transport,
		BatchSize:          1,
		MaxRetries:         posthog.Ptr(0),
		BatchUploadTimeout: uploadTimeout,
		ShutdownTimeout:    uploadTimeout,
		IsServer:           posthog.Ptr(false),
		DisableGeoIP:       posthog.Ptr(true),
		Callback:           result,
		Logger:             silentLogger{},
	})
	if err != nil {
		return
	}
	defer func() { go func() { _ = client.Close() }() }()

	event := posthog.Capture{DistinctId: id, Event: eventName, Properties: posthog.Properties(properties)}
	event.Properties["$process_person_profile"] = false
	if err := client.Enqueue(event); err != nil {
		return
	}
	select {
	case <-result.done:
	case <-time.After(uploadTimeout):
	}
}

func oneRequestTransport() http.RoundTripper {
	t, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		return http.DefaultTransport
	}
	t = t.Clone()
	t.DisableKeepAlives = true
	return t
}

type deliveryResult struct {
	once sync.Once
	done chan struct{}
}

func (r *deliveryResult) Success(posthog.APIMessage) { r.once.Do(func() { close(r.done) }) }

func (r *deliveryResult) Failure(posthog.APIMessage, error) { r.once.Do(func() { close(r.done) }) }

type silentLogger struct{}

func (silentLogger) Debugf(string, ...any) {}
func (silentLogger) Logf(string, ...any)   {}
func (silentLogger) Warnf(string, ...any)  {}
func (silentLogger) Errorf(string, ...any) {}

type printTransport struct {
	out  io.Writer
	note string
}

func (p printTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	defer req.Body.Close()
	var body struct {
		Batch []json.RawMessage `json:"batch"`
	}
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		return nil, err
	}
	for _, event := range body.Batch {
		fmt.Fprintf(p.out, "pobear: telemetry debug (%s): %s\n", p.note, event)
	}
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("{}")), Request: req}, nil
}
