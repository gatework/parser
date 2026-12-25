package parser

import (
	"fmt"
	"iter"
	"log/slog"
)

// Fragment is a half-open interval in a View. Its visible bytes may come
// from multiple disjoint raw Spans. The zero value denotes empty text.
type Fragment struct {
	view       View
	start, end int
}

// View returns the view selected by the fragment.
func (f Fragment) View() View { return f.view }

// StartByte returns the first byte offset in the view.
func (f Fragment) StartByte() int { return f.start }

// EndByte returns the exclusive end offset in the view.
func (f Fragment) EndByte() int { return f.end }

// Text returns the selected visible bytes.
func (f Fragment) Text() string { return f.view.Text()[f.start:f.end] }

// Slice returns a subfragment using offsets relative to this fragment.
func (f Fragment) Slice(start, end int) (Fragment, bool) {
	if start < 0 || end < start || end > f.end-f.start {
		return Fragment{}, false
	}
	return Fragment{view: f.view, start: f.start + start, end: f.start + end}, true
}

// LineNumber returns the original physical line at the start, or zero at EOF.
func (f Fragment) LineNumber() int {
	raw, _ := f.view.origin(f.start)
	l, _ := f.view.content.LineAt(raw)
	return l.Number()
}

// Spans yields the original source ranges that concatenate to Text.
// Lookup costs O(log gaps + intersecting gaps). Empty fragments have no spans.
func (f Fragment) Spans() iter.Seq[Span] {
	return func(yield func(Span) bool) {
		raw, i := f.view.origin(f.start)
		start := f.start
		p := f.view.filter
		for p != nil && i < len(p.positions) && p.positions[i] < f.end {
			end := p.positions[i]
			if start < end && !yield(Span{content: f.view.content, start: raw, end: raw + (end - start)}) {
				return
			}
			raw = p.removed[i].Span.end
			start = end
			i++
		}
		if start < f.end {
			yield(Span{content: f.view.content, start: raw, end: raw + (f.end - start)})
		}
	}
}

// Format prints only the visible byte offsets.
func (f Fragment) Format(state fmt.State, _ rune) {
	_, _ = fmt.Fprintf(state, "parser.Fragment[%d,%d)", f.start, f.end)
}

// LogValue returns only the visible byte offsets.
func (f Fragment) LogValue() slog.Value {
	return slog.GroupValue(slog.Int("start", f.start), slog.Int("end", f.end))
}
