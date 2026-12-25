package table

import (
	"fmt"
	"iter"
	"log/slog"
	"slices"
	"strings"

	"github.com/gatework/parser"
)

var (
	_ fmt.Formatter  = Table{}
	_ fmt.Formatter  = Row{}
	_ fmt.Formatter  = Cell{}
	_ slog.LogValuer = Table{}
	_ slog.LogValuer = Row{}
	_ slog.LogValuer = Cell{}
)

// Table is one immutable table in source order. Repeated headers of the same
// layout on consecutive pages belong to a single table.
type Table struct {
	variant int
	columns Columns
	headers []parser.Fragment
	rulers  []parser.Fragment
	rows    []Row
}

// Variant returns the index in Schema.Headers or -1 without a header.
func (t Table) Variant() int {
	if len(t.headers) == 0 {
		return -1
	}
	return t.variant
}

// Columns returns the initial layout. A later page can change the offsets.
func (t Table) Columns() Columns { return t.columns }

// Headers yields all header lines, including repeats.
func (t Table) Headers() iter.Seq[parser.Fragment] { return slices.Values(t.headers) }

// Rulers yields all ruler lines, including repeats.
func (t Table) Rulers() iter.Seq[parser.Fragment] { return slices.Values(t.rulers) }

// Len returns the number of logical rows.
func (t Table) Len() int { return len(t.rows) }

// Rows yields logical rows in source order.
func (t Table) Rows() iter.Seq[Row] { return slices.Values(t.rows) }

// Format summarizes the table without printing the source.
func (t Table) Format(f fmt.State, _ rune) {
	_, _ = fmt.Fprintf(f, "table.Table{columns: %d, rows: %d}", t.columns.Len(), len(t.rows))
}

// LogValue logs layout counts only.
func (t Table) LogValue() slog.Value {
	return slog.GroupValue(slog.Int("columns", t.columns.Len()), slog.Int("rows", len(t.rows)))
}

// Row is a logical record with one or more physical lines.
type Row struct {
	columns Columns
	first   parser.Fragment
	extra   []parser.Fragment
	cells   []Cell
}

// Columns returns the layout used to decode this row.
func (r Row) Columns() Columns { return r.columns }

// Lines yields the original visible lines in order, including indentation.
func (r Row) Lines() iter.Seq[parser.Fragment] { return fragments(r.first, r.extra) }

// Cells yields all cells in column order, including empty ones.
func (r Row) Cells() iter.Seq[Cell] { return slices.Values(r.cells) }

// Cell returns cell i (zero-based). Empty cells are present.
func (r Row) Cell(i int) (Cell, bool) {
	if i < 0 || i >= len(r.cells) {
		return Cell{}, false
	}
	return r.cells[i], true
}

// Format summarizes the row without printing its contents.
func (r Row) Format(f fmt.State, _ rune) {
	_, _ = fmt.Fprintf(f, "table.Row{cells: %d}", len(r.cells))
}

// LogValue reports the cell count only.
func (r Row) LogValue() slog.Value {
	return slog.GroupValue(slog.Int("cells", len(r.cells)))
}

// Cell is a value and its continuations. Each part retains its source.
type Cell struct {
	first parser.Fragment
	extra []parser.Fragment
}

// Parts yields trimmed fragments in source order, including an empty first
// fragment for an empty column.
func (c Cell) Parts() iter.Seq[parser.Fragment] { return fragments(c.first, c.extra) }

// Text joins nonempty trimmed parts with one space. A single-part cell shares
// its storage with the view.
func (c Cell) Text() string {
	if len(c.extra) == 0 {
		return c.first.Text()
	}
	var b strings.Builder
	b.WriteString(c.first.Text())
	for _, part := range c.extra {
		if b.Len() != 0 {
			b.WriteByte(' ')
		}
		b.WriteString(part.Text())
	}
	return b.String()
}

// Format summarizes the cell without printing its contents.
func (c Cell) Format(f fmt.State, _ rune) {
	_, _ = fmt.Fprintf(f, "table.Cell{continuations: %d}", len(c.extra))
}

// LogValue reports the continuation count only.
func (c Cell) LogValue() slog.Value {
	return slog.GroupValue(slog.Int("continuations", len(c.extra)))
}

func fragments(first parser.Fragment, extra []parser.Fragment) iter.Seq[parser.Fragment] {
	return func(yield func(parser.Fragment) bool) {
		if first == (parser.Fragment{}) || !yield(first) {
			return
		}
		for _, part := range extra {
			if !yield(part) {
				return
			}
		}
	}
}
