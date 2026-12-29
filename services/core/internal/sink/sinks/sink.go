package sinks

import "github.com/Decodo/pobear/pkg/jobresult"

type Item struct {
	URL         string              `json:"url,omitempty" yaml:"url,omitempty"`
	Query       string              `json:"query,omitempty" yaml:"query,omitempty"`
	FinalURL    string              `json:"finalUrl,omitempty" yaml:"finalUrl,omitempty"`
	ParentURL   string              `json:"parentUrl" yaml:"parentUrl"`
	Status      int                 `json:"status" yaml:"status"`
	Headers     map[string][]string `json:"headers,omitempty" yaml:"headers,omitempty"`
	Body        *string             `json:"body,omitempty" yaml:"body,omitempty"`
	Depth       int                 `json:"depth" yaml:"depth"`
	Data        map[string]any      `json:"data,omitempty" yaml:"data,omitempty"`
	Tier        string              `json:"tier" yaml:"tier"`
	Step        string              `json:"step,omitempty" yaml:"step,omitempty"`
	BlockReason string              `json:"blockReason,omitempty" yaml:"blockReason,omitempty"`
	Attempts    []Attempt           `json:"attempts,omitempty" yaml:"attempts,omitempty"`
}

type Attempt = jobresult.Attempt
