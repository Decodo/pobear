package sinks_test

import (
	"encoding/json"
	"sort"
	"testing"

	"github.com/Decodo/pobear/services/core/internal/sink/sinks"
)

func TestItemJSON(t *testing.T) {
	tests := []struct {
		name       string
		item       sinks.Item
		wantKeys   map[string]bool
		wantValues map[string]any
	}{
		{
			name: "fully populated",
			item: sinks.Item{
				URL:       "https://example.com",
				FinalURL:  "https://example.com/",
				ParentURL: "https://example.com/parent",
				Status:    200,
				Headers:   map[string][]string{"Content-Type": {"text/html"}},
				Body:      new("<!doctype html>hello"),
				Depth:     1,
				Data:      map[string]any{"title": "Example"},
			},
			wantKeys: map[string]bool{
				"url": true, "finalUrl": true, "parentUrl": true, "status": true,
				"headers": true, "body": true, "depth": true, "data": true,
			},
			wantValues: map[string]any{
				"url":       "https://example.com",
				"finalUrl":  "https://example.com/",
				"parentUrl": "https://example.com/parent",
				"status":    float64(200),
				"body":      "<!doctype html>hello",
				"depth":     float64(1),
			},
		},
		{
			name: "minimal (zero values)",
			item: sinks.Item{
				URL:    "https://example.com",
				Status: 200,
			},
			wantKeys: map[string]bool{
				"url": true, "parentUrl": true, "status": true,
				"depth":    true,
				"finalUrl": false, "query": false, "headers": false, "data": false, "body": false,
			},
			wantValues: map[string]any{
				"url":       "https://example.com",
				"parentUrl": "",
			},
		},
		{
			name: "query item",
			item: sinks.Item{
				Query:  "iphone 15",
				Status: 200,
				Tier:   "provider",
			},
			wantKeys: map[string]bool{"query": true, "url": false, "finalUrl": false},
			wantValues: map[string]any{
				"query": "iphone 15",
			},
		},
		{
			name: "empty body kept",
			item: sinks.Item{
				URL:    "https://example.com",
				Status: 204,
				Body:   new(""),
			},
			wantKeys: map[string]bool{"body": true},
			wantValues: map[string]any{
				"body": "",
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			raw, err := json.Marshal(tc.item)
			if err != nil {
				t.Fatalf("Marshal: %v", err)
			}

			var m map[string]any
			if err := json.Unmarshal(raw, &m); err != nil {
				t.Fatalf("Unmarshal into map: %v", err)
			}

			for key, wantPresent := range tc.wantKeys {
				_, present := m[key]
				if present != wantPresent {
					t.Errorf("key %q: present = %v, want %v (json: %s)", key, present, wantPresent, raw)
				}
			}

			for key, want := range tc.wantValues {
				got, present := m[key]
				if !present {
					t.Errorf("key %q: expected to be present with value %v, but missing", key, want)
					continue
				}
				if got != want {
					t.Errorf("key %q = %v (%T), want %v (%T)", key, got, got, want, want)
				}
			}
		})
	}
}

func TestItemBodyIsLiteralStringNotBase64(t *testing.T) {
	item := sinks.Item{Body: new("<!doctype html>plain text body")}

	raw, err := json.Marshal(item)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}

	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("Unmarshal into map: %v", err)
	}

	got, ok := m["body"].(string)
	if !ok {
		t.Fatalf("body is not a string in decoded JSON: %v", m["body"])
	}
	if got != *item.Body {
		t.Errorf("body = %q, want literal %q (not base64-encoded)", got, *item.Body)
	}
}

func TestItemJSONFieldsAreStable(t *testing.T) {
	encoded, err := json.Marshal(sinks.Item{URL: "https://a.test", FinalURL: "https://a.test/", Body: new(""), Data: map[string]any{"x": 1}})
	if err != nil {
		t.Fatalf("marshalling an item: %v", err)
	}
	var got map[string]json.RawMessage
	if err := json.Unmarshal(encoded, &got); err != nil {
		t.Fatalf("unmarshalling an item: %v", err)
	}

	want := []string{"url", "finalUrl", "parentUrl", "status", "body", "depth", "data", "tier"}
	if len(got) != len(want) {
		t.Fatalf("item has %d fields %v, want %d %v", len(got), keysOf(got), len(want), want)
	}
	for _, name := range want {
		if _, ok := got[name]; !ok {
			t.Errorf("item is missing documented field %q", name)
		}
	}
}

func keysOf(m map[string]json.RawMessage) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
