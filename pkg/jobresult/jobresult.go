// Package jobresult holds job outcome types shared across the job executor,
// crawl walker, and CLI command layer.
package jobresult

import "github.com/Decodo/pobear/pkg/fault"

type Outcome int

const (
	Succeeded Outcome = iota
	Failed
	Skipped
)

type Item struct {
	URL       string
	Query     string
	ParentURL string
	Depth     int
	Outcome   Outcome
	Kind      fault.Kind
	Err       string
	Tier      string
	Step      string
	Status    int
	Reason    string
	Attempts  []Attempt
}

type Attempt struct {
	Tier   string `json:"tier" yaml:"tier"`
	Step   string `json:"step,omitempty" yaml:"step,omitempty"`
	Status int    `json:"status,omitempty" yaml:"status,omitempty"`
	Reason string `json:"reason,omitempty" yaml:"reason,omitempty"`
	Ms     int64  `json:"ms" yaml:"ms"`
}

type Result struct {
	Succeeded   int
	Failed      int
	Skipped     int
	Empty       int
	Kinds       []fault.Kind
	Errors      []string
	SkippedURLs []string
	Items       []Item
}
