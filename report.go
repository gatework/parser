package parser

import (
	"errors"
	"slices"
)

// DefaultMaxItems bounds the entries or exclusions in one parsing pass.
const DefaultMaxItems = 1_000_000

var (
	// ErrIncomplete reports a recoverable structural fault in strict mode.
	ErrIncomplete = errors.New("parser: incomplete result")
	// ErrInvalidRules indicates an inconsistent or unusable rule definition.
	ErrInvalidRules = errors.New("parser: invalid rules")
)

// Code is a stable diagnostic or exclusion identifier. Use constants, never
// device-supplied values, as codes may appear in logs.
type Code string

// Diagnostic points to a problem in the original source. Line is one-based,
// or zero when the position is EOF. At may refer to several source spans.
type Diagnostic struct {
	Code Code
	Line int
	At   Fragment
}

// Options controls a single parsing pass. Strict suppresses incomplete
// results. Zero budgets allow 1,000,000 items and 1,000 diagnostics.
// Negative budgets are invalid. Resource exhaustion is always fatal.
type Options struct {
	Strict         bool
	MaxItems       int
	MaxDiagnostics int
}

// Validate rejects invalid budgets before inspecting any input.
func (o Options) Validate() error {
	if o.MaxItems < 0 || o.MaxDiagnostics < 0 {
		return ErrInvalidLimits
	}
	return nil
}

// CheckItems validates the number of structural items for this pass.
func (o Options) CheckItems(count int) error {
	limit := o.MaxItems
	if limit == 0 {
		limit = DefaultMaxItems
	}
	if count < 0 || limit < 0 {
		return ErrInvalidLimits
	}
	if count > limit {
		return &LimitError{Resource: ResourceItems, Limit: limit, Observed: count}
	}
	return nil
}

// Report collects diagnostics in encounter order. Its zero value is complete.
// Complete describes structural parsing, independent of business recognition.
type Report struct{ diagnostics []Diagnostic }

// Add records a fault or returns a hard limit error. Callers must check the
// error and discard the partial result on failure.
func (r *Report) Add(o Options, code Code, at Fragment) error {
	limit := o.MaxDiagnostics
	if limit < 0 {
		return ErrInvalidLimits
	}
	if limit == 0 {
		limit = 1000
	}
	if len(r.diagnostics) >= limit {
		return &LimitError{Resource: ResourceDiagnostics, Limit: limit, Observed: len(r.diagnostics) + 1}
	}
	r.diagnostics = append(r.diagnostics, Diagnostic{Code: code, Line: at.LineNumber(), At: at})
	return nil
}

// Diagnostics returns an independent snapshot in encounter order.
func (r *Report) Diagnostics() []Diagnostic { return slices.Clone(r.diagnostics) }

// Complete reports whether no structural problems were observed.
func (r *Report) Complete() bool { return len(r.diagnostics) == 0 }

// Err reports ErrIncomplete only for an incomplete strict pass.
func (r *Report) Err(o Options) error {
	if o.Strict && !r.Complete() {
		return ErrIncomplete
	}
	return nil
}
