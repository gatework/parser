package table

import (
	"context"
	"strings"

	"github.com/gatework/parser"
)

const (
	// CodeHeader reports an unrecognized header or an absent expected layout.
	CodeHeader parser.Code = "table.header"
	// CodeRuler reports a missing ruler or an inconsistent column count.
	CodeRuler parser.Code = "table.ruler"
	// CodeShortRow reports a line ending before the final column.
	CodeShortRow parser.Code = "table.short_row"
	// CodeMisaligned reports a width or inferred column boundary mismatch.
	CodeMisaligned parser.Code = "table.misaligned"
	// CodeContinuation reports an extra line without a reliable destination.
	CodeContinuation parser.Code = "table.continuation"
)

// Parse assembles tables in source order. Repeated headings recompute
// positions. A different layout or an end line separates tables. Preamble
// lines outside a requested layout remain in view for other parsers.
//
// By default, malformed rows produce diagnostics and are excluded from the
// result. A malformed header closes the table until a known layout appears.
// A strict incomplete pass returns no tables and an inspectable report.
// Cancellation, invalid rules and resource exhaustion discard all results.
func Parse(ctx context.Context, view parser.View, schema Schema) ([]Table, parser.Report, error) {
	if err := ctx.Err(); err != nil {
		return nil, parser.Report{}, err
	}
	s, err := schema.validated()
	if err != nil {
		return nil, parser.Report{}, err
	}
	a := assembler{schema: s}
	for line := range view.All() {
		if err := ctx.Err(); err != nil {
			return nil, parser.Report{}, err
		}
		if err := a.consume(ctx, line); err != nil {
			return nil, parser.Report{}, err
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, parser.Report{}, err
	}
	if err := a.finish(); err != nil {
		return nil, parser.Report{}, err
	}
	if err := a.report.Err(s.Options); err != nil {
		return nil, a.report, err
	}
	return a.tables, a.report, nil
}

// assembler owns all mutable parsing state. A data error breaks the
// continuation chain. A layout error also invalidates the column positions.
type assembler struct {
	schema Schema
	report parser.Report
	tables []Table
	items  int

	first       parser.Fragment
	columns     Columns
	active      bool
	canContinue bool

	waiting bool
	header  parser.Fragment
	variant int
}

func (a *assembler) consume(ctx context.Context, line parser.Fragment) error {
	s := &a.schema
	if s.Skip != nil && s.Skip(line) {
		return nil
	}
	text := line.Text()
	if s.End != nil && s.End(line) || s.End == nil && strings.Trim(text, " \t") == "" {
		a.active = false
		return a.finishHeader()
	}
	if a.first == (parser.Fragment{}) {
		a.first = line
	}
	variant, starts, candidate := s.header(text)
	if candidate || s.IsHeader != nil && s.IsHeader(line) {
		return a.heading(ctx, line, variant, starts)
	}
	if s.Ruler != 0 && (a.waiting || len(s.Headers) == 0) {
		positions, err := a.ruler(text)
		if err != nil {
			return err
		}
		if len(positions) > 0 {
			return a.open(ctx, line, positions)
		}
		if a.waiting {
			return a.finishHeader()
		}
	}
	if s.Continuation != nil {
		if column, ok := s.Continuation(line); ok {
			return a.extend(line, column)
		}
	}
	if !a.active {
		if len(s.Headers) > 0 || s.Ruler != 0 {
			return nil
		}
		if err := a.open(ctx, line, nil); err != nil {
			return err
		}
	}
	return a.row(ctx, line)
}

func (a *assembler) heading(ctx context.Context, line parser.Fragment, variant int, starts []int) error {
	if err := a.finishHeader(); err != nil {
		return err
	}
	if variant < 0 {
		return a.layoutError(CodeHeader, line)
	}
	a.header, a.variant = line, variant
	if a.schema.Ruler != 0 {
		a.waiting = true
		return nil
	}
	return a.open(ctx, line, starts)
}

func (a *assembler) ruler(text string) ([]int, error) {
	marker := a.schema.Ruler
	for i := range len(text) {
		if text[i] != marker && !isSpace(text[i]) {
			return nil, nil
		}
	}
	var starts []int
	for i := range len(text) {
		if text[i] == marker && (i == 0 || text[i-1] != marker) {
			if err := a.schema.Options.CheckItems(a.items + len(starts) + 1); err != nil {
				return nil, err
			}
			starts = append(starts, i)
		}
	}
	return starts, nil
}

func (a *assembler) open(ctx context.Context, line parser.Fragment, starts []int) error {
	a.waiting = false
	s := &a.schema
	if s.Ruler != 0 && len(s.Headers) > 0 && len(starts) != len(s.Headers[a.variant]) {
		return a.layoutError(CodeRuler, line)
	}
	cols, code, err := s.layout(ctx, line.Text(), starts)
	if err != nil {
		return err
	}
	if code != "" {
		return a.layoutError(code, line)
	}
	if err := a.reserve(cols.Len()); err != nil {
		return err
	}
	if !a.active || a.current().variant != a.variant || a.columns.Len() != cols.Len() {
		a.tables = append(a.tables, Table{variant: a.variant, columns: cols})
		a.canContinue = false
	}
	t := a.current()
	if len(s.Headers) > 0 {
		t.headers = append(t.headers, a.header)
	}
	if s.Ruler != 0 {
		t.rulers = append(t.rulers, line)
	}
	a.active, a.columns = true, cols
	return nil
}

func (a *assembler) row(ctx context.Context, line parser.Fragment) error {
	if err := a.reserve(a.columns.Len()); err != nil {
		return err
	}
	cells, code, err := a.columns.split(ctx, line, a.schema.Width)
	if err != nil {
		return err
	}
	if code != "" {
		a.canContinue = false
		return a.report.Add(a.schema.Options, code, line)
	}
	t := a.current()
	t.rows = append(t.rows, Row{first: line, columns: a.columns, cells: cells})
	a.canContinue = true
	return nil
}

func (a *assembler) extend(line parser.Fragment, column int) error {
	part := trimmed(line, 0, len(line.Text()))
	if !a.active || !a.canContinue || column < 0 || column >= a.columns.Len() || part.Text() == "" {
		a.canContinue = false
		return a.report.Add(a.schema.Options, CodeContinuation, line)
	}
	if err := a.reserve(1); err != nil {
		return err
	}
	t := a.current()
	row := &t.rows[len(t.rows)-1]
	row.extra = append(row.extra, line)
	cell := &row.cells[column]
	cell.extra = append(cell.extra, part)
	return nil
}

func (a *assembler) reserve(n int) error {
	a.items += n
	return a.schema.Options.CheckItems(a.items)
}

func (a *assembler) current() *Table { return &a.tables[len(a.tables)-1] }

func (a *assembler) layoutError(code parser.Code, line parser.Fragment) error {
	a.active = false
	return a.report.Add(a.schema.Options, code, line)
}

func (a *assembler) finishHeader() error {
	if !a.waiting {
		return nil
	}
	a.waiting = false
	return a.layoutError(CodeRuler, a.header)
}

func (a *assembler) finish() error {
	if err := a.finishHeader(); err != nil {
		return err
	}
	if len(a.tables) == 0 && a.first != (parser.Fragment{}) && a.report.Complete() {
		return a.report.Add(a.schema.Options, CodeHeader, a.first)
	}
	return nil
}
