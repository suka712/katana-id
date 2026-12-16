// Package normalize serves the normalization API described in api/openapi.yaml.
// Each normalizer is a pure function of its request; everything about HTTP,
// limits and the shared response envelope lives here.
package normalize

import (
	"context"
	"encoding/json"
	"time"
)

type Status string

const (
	StatusOK       Status = "ok"
	StatusPartial  Status = "partial"
	StatusUnparsed Status = "unparsed"
)

// Context is the resolved request context. Defaults are already applied.
type Context struct {
	Reference time.Time
	Location  *time.Location
	Locales   []string
	Country   string
}

type Request struct {
	Input   string
	Context Context
	Options json.RawMessage
}

// Span is a part of the input that was used. Offsets count code points.
type Span struct {
	Start int    `json:"start"`
	End   int    `json:"end"`
	Text  string `json:"text"`
}

type Alternative struct {
	Result     any     `json:"result"`
	Confidence float64 `json:"confidence"`
}

type Outcome struct {
	Status       Status
	Result       any // nil when unparsed
	Confidence   float64
	Alternatives []Alternative
	Spans        []Span
	Warnings     []string
}

type Example struct {
	Request json.RawMessage `json:"request"`
}

type Descriptor struct {
	ID            string          `json:"id"`
	Version       string          `json:"version"`
	Description   string          `json:"description"`
	OptionsSchema json.RawMessage `json:"options_schema"`
	ResultSchema  json.RawMessage `json:"result_schema"`
	Examples      []Example       `json:"examples,omitempty"`
}

type Normalizer interface {
	Descriptor() Descriptor
	// Normalize returns an *OptionsError for bad options. Any other error is internal.
	Normalize(ctx context.Context, req Request) (Outcome, error)
}

// OptionsError reports options that don't match the normalizer's schema.
type OptionsError struct{ Detail string }

func (e *OptionsError) Error() string { return e.Detail }
