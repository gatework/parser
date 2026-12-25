package parser

import (
	"fmt"
	"iter"
	"log/slog"
	"math/bits"
)

// Coverage records acknowledged bytes of a single View, independently of
// any line Cursor. Its zero value covers an empty view. Do not copy after
// first use or use concurrently.
type Coverage struct {
	noCopy noCopy
	view   View
	flags  marks
}

// Coverage creates a fresh byte tracker costing one bit per visible byte.
func (v View) Coverage() *Coverage {
	return &Coverage{view: v, flags: newMarks(v.Len())}
}

// Mark acknowledges the entire fragment. A fragment from another view
// returns ErrSourceRange without changing any marks.
func (c *Coverage) Mark(f Fragment) error {
	return c.set(f, true)
}

// Unmark makes a fragment pending again.
func (c *Coverage) Unmark(f Fragment) error {
	return c.set(f, false)
}

// IsMarked reports whether every byte in f has been acknowledged.
// An empty fragment of the same view is always marked.
func (c *Coverage) IsMarked(f Fragment) (bool, error) {
	if f.view != c.view {
		return false, ErrSourceRange
	}
	return c.flags.nextUnparsed(f.start, f.end) >= f.end, nil
}

// RemainingBytes reports the pending byte count in constant time.
func (c *Coverage) RemainingBytes() int { return c.flags.unparsed }

// Remaining yields maximal unmarked fragments in order. Changes made by
// the caller affect the portion after the last yielded fragment.
func (c *Coverage) Remaining() iter.Seq[Fragment] {
	return func(yield func(Fragment) bool) {
		n := c.view.Len()
		for pos := 0; pos < n; {
			start := c.flags.nextUnparsed(pos, n)
			if start == n {
				return
			}
			pos = c.flags.nextMarked(start, n)
			if !yield(Fragment{view: c.view, start: start, end: pos}) {
				return
			}
		}
	}
}

// Format reports only the remaining byte count.
func (c *Coverage) Format(f fmt.State, _ rune) {
	_, _ = fmt.Fprintf(f, "parser.Coverage{remaining: %d}", c.RemainingBytes())
}

// LogValue reports only the remaining byte count.
func (c *Coverage) LogValue() slog.Value {
	return slog.GroupValue(slog.Int("remaining", c.RemainingBytes()))
}

func (c *Coverage) set(f Fragment, marked bool) error {
	if c.view != f.view {
		return ErrSourceRange
	}
	c.flags.setRange(f.start, f.end, marked)
	return nil
}

// nextMarked finds the first mark or the logical end, including padding.
func (m *marks) nextMarked(from, n int) int {
	for from < n {
		w := from / 64
		if set := m.words[w] >> (from % 64); set != 0 {
			return from + bits.TrailingZeros64(set)
		}
		from = (w + 1) * 64
	}
	return n
}
