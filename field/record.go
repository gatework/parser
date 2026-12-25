package field

import (
	"context"
	"fmt"
	"iter"
	"slices"
	"strings"

	"github.com/gatework/parser"
)

const (
	// CodeUnmatchedLine identifies a line with no label or continuation rule.
	CodeUnmatchedLine parser.Code = "field.unmatched_line"
	// CodeOrphanContinuation identifies a continuation without a preceding field.
	CodeOrphanContinuation parser.Code = "field.orphan_continuation"
)

// Rules describes a series of labelled records. Callbacks are invoked
// synchronously and only during Parse.
type Rules struct {
	// Options bounds all entries and continuation lines together.
	Options parser.Options
	// Separator defaults to a colon.
	Separator string
	// Labels resolves aliases. Unrecognized labels keep their spelling.
	Labels LabelTable
	// Start is an optional canonical name that begins a new record.
	Start string
	// Skip ignores a line without ending the current record. It runs first.
	Skip func(parser.Fragment) bool
	// Boundary ends the current record in addition to blank lines.
	Boundary func(parser.Fragment) bool
	// Continue overrides automatic continuation detection. It runs before
	// label splitting, allowing a wrapped value to contain the separator.
	Continue func(parser.Fragment) bool
}

// Record holds an immutable sequence of fields in source order.
type Record struct {
	entries []Entry
}

// Entries yields each entry in order, including repeated names.
func (r Record) Entries() iter.Seq[Entry] { return slices.Values(r.entries) }

// Lookup finds the first entry with this exact canonical or unmapped name.
// An entry whose value is empty is still present.
func (r Record) Lookup(name string) (Entry, bool) {
	for _, entry := range r.entries {
		if name == entry.Name() {
			return entry, true
		}
	}
	return Entry{}, false
}

// Format reports the field count without displaying source text.
func (r Record) Format(f fmt.State, _ rune) {
	_, _ = fmt.Fprintf(f, "field.Record{entries: %d}", len(r.entries))
}

// Entry is a labelled value with zero or more continuation lines.
type Entry struct {
	line           parser.Fragment
	separatorStart int
	valueStart     int
	name           *string
	continued      []parser.Fragment
}

// Name returns the canonical name, or the label itself when unmapped.
func (e Entry) Name() string {
	if e.name != nil {
		return *e.name
	}
	return e.Label().Text()
}

// Label returns the original label without surrounding horizontal whitespace.
func (e Entry) Label() parser.Fragment {
	label, _ := e.line.Slice(0, e.separatorStart)
	return trim(label)
}

// Lines yields all contributing line bodies in order, including indentation.
func (e Entry) Lines() iter.Seq[parser.Fragment] {
	return func(yield func(parser.Fragment) bool) {
		if e.separatorStart == 0 || !yield(e.line) {
			return
		}
		for _, line := range e.continued {
			if !yield(line) {
				return
			}
		}
	}
}

// Parts yields the trimmed initial value (even if empty), then each
// continuation with its original location and surrounding whitespace removed.
func (e Entry) Parts() iter.Seq[parser.Fragment] {
	return func(yield func(parser.Fragment) bool) {
		if e.separatorStart == 0 || !yield(e.first()) {
			return
		}
		for _, line := range e.continued {
			if !yield(trim(line)) {
				return
			}
		}
	}
}

// Value joins nonempty parts with a single space. Use Parts or Lines to
// retain exact boundaries, indentation and provenance.
func (e Entry) Value() string {
	if len(e.continued) == 0 {
		return e.first().Text()
	}
	var b strings.Builder
	for part := range e.Parts() {
		if part.Text() != "" {
			if b.Len() != 0 {
				b.WriteByte(' ')
			}
			b.WriteString(part.Text())
		}
	}
	return b.String()
}

// Format reports the field's location without displaying source text.
func (e Entry) Format(f fmt.State, _ rune) {
	_, _ = fmt.Fprintf(f, "field.Entry{line: %d}", e.line.LineNumber())
}

func (e Entry) first() parser.Fragment {
	value, _ := e.line.Slice(e.valueStart, len(e.line.Text()))
	return trim(value)
}

// Parse groups labelled lines into records, retaining repeated fields. By
// default an unlabelled line indented deeper than the previous label continues
// its value. A blank, boundary or unrecognized line ends the record. Unmatched
// lines and orphan continuations produce diagnostics.
func Parse(ctx context.Context, view parser.View, rules Rules) ([]Record, parser.Report, error) {
	if err := ctx.Err(); err != nil {
		return nil, parser.Report{}, err
	}
	if err := rules.Options.Validate(); err != nil {
		return nil, parser.Report{}, err
	}
	if rules.Separator == "" {
		rules.Separator = ":"
	}
	if strings.ContainsAny(rules.Separator, "\r\n") {
		return nil, parser.Report{}, fmt.Errorf("%w: multiline field separator", parser.ErrInvalidRules)
	}
	b := recordBuilder{rules: rules}
	for line := range view.All() {
		if err := ctx.Err(); err != nil {
			return nil, parser.Report{}, err
		}
		if err := b.add(line); err != nil {
			return nil, parser.Report{}, err
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, parser.Report{}, err
	}
	if err := b.report.Err(rules.Options); err != nil {
		return nil, b.report, err
	}
	b.flush()
	return b.records, b.report, nil
}

type recordBuilder struct {
	rules   Rules
	report  parser.Report
	records []Record
	entries []Entry
	items   int
	indent  int
}

func (b *recordBuilder) flush() {
	if len(b.entries) != 0 {
		b.records = append(b.records, Record{entries: b.entries})
		b.entries = nil
		b.indent = 0
	}
}

func (b *recordBuilder) add(line parser.Fragment) error {
	r := b.rules
	if r.Skip != nil && r.Skip(line) {
		return nil
	}
	s := line.Text()
	body := strings.TrimLeft(s, " \t")
	if body == "" || r.Boundary != nil && r.Boundary(line) {
		b.flush()
		return nil
	}
	indent := len(s) - len(body)
	continuation := r.Continue != nil && r.Continue(line)
	index := strings.Index(s, r.Separator)
	labelled := index > indent
	if r.Continue == nil {
		continuation = !labelled && indent > b.indent
	}
	if continuation && len(b.entries) == 0 {
		return b.report.Add(r.Options, CodeOrphanContinuation, line)
	}
	if !continuation && !labelled {
		b.flush()
		return b.report.Add(r.Options, CodeUnmatchedLine, line)
	}
	b.items++
	if err := r.Options.CheckItems(b.items); err != nil {
		return err
	}
	if continuation {
		last := &b.entries[len(b.entries)-1]
		last.continued = append(last.continued, line)
		return nil
	}
	entry := Entry{line: line, separatorStart: index, valueStart: index + len(r.Separator)}
	entry.name = r.Labels.resolve(entry.Label().Text())
	if r.Start != "" && r.Start == entry.Name() {
		b.flush()
	}
	b.entries = append(b.entries, entry)
	b.indent = indent
	return nil
}
