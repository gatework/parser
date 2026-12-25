package parser

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"log/slog"
	"slices"
	"sort"
	"strings"
)

// ErrSourceRange indicates an invalid range or a foreign source or view.
var ErrSourceRange = errors.New("parser: invalid source range")

// Exclusion identifies a nonempty range hidden in a View and its reason.
type Exclusion struct {
	Span   Span
	Reason Code
}

// View is immutable visible text with a reversible mapping to original bytes.
// Content.View is an identity mapping. Its zero value is empty.
type View struct {
	content Content
	filter  *projection
}

// Each exclusion occupies no visible bytes. positions[i] is the visible
// offset where the corresponding deletion occurred. Equal offsets describe
// adjacent deletions. A binary search finds the next gap for any fragment.
type projection struct {
	text      *string
	removed   []Exclusion
	positions []int
}

// Exclude creates a View by deleting ordered, disjoint, nonempty spans from c.
// It copies the exclusion metadata and never changes the source or a Cursor.
// Options.MaxItems limits the number of exclusions.
func (c Content) Exclude(ctx context.Context, exclusions []Exclusion, options Options) (View, error) {
	if err := ctx.Err(); err != nil {
		return View{}, err
	}
	if err := options.Validate(); err != nil {
		return View{}, err
	}
	if err := options.CheckItems(len(exclusions)); err != nil {
		return View{}, err
	}
	if len(exclusions) == 0 {
		return c.View(), nil
	}
	size := len(c.Text())
	prev := 0
	for _, ex := range exclusions {
		s := ex.Span
		if s.content != c || s.start < prev || s.start == s.end {
			return View{}, ErrSourceRange
		}
		size -= s.end - s.start
		prev = s.end
	}
	var b strings.Builder
	b.Grow(size)
	p := &projection{removed: slices.Clone(exclusions), positions: make([]int, len(exclusions))}
	prev = 0
	for i, ex := range exclusions {
		if err := ctx.Err(); err != nil {
			return View{}, err
		}
		b.WriteString(c.Text()[prev:ex.Span.start])
		p.positions[i] = b.Len()
		prev = ex.Span.end
	}
	b.WriteString(c.Text()[prev:])
	text := b.String()
	p.text = &text
	if err := ctx.Err(); err != nil {
		return View{}, err
	}
	return View{content: c, filter: p}, nil
}

// Content returns the original unfiltered source.
func (v View) Content() Content { return v.content }

// Exclusions returns an independent snapshot in original source order.
func (v View) Exclusions() []Exclusion {
	if v.filter == nil {
		return nil
	}
	return slices.Clone(v.filter.removed)
}

// Text explicitly exposes the visible bytes, which may include credentials.
func (v View) Text() string {
	if v.filter == nil {
		return v.content.Text()
	}
	return *v.filter.text
}

// Len returns the number of visible bytes.
func (v View) Len() int { return len(v.Text()) }

// Fragment selects visible bytes [start,end). Empty ranges are valid at EOF.
func (v View) Fragment(start, end int) (Fragment, bool) {
	if start < 0 || end < start || end > v.Len() {
		return Fragment{}, false
	}
	return Fragment{view: v, start: start, end: end}, true
}

// All yields visible line bodies, without endings, including empty lines.
// It recognizes CRLF as one ending, as well as lone CR or LF.
func (v View) All() iter.Seq[Fragment] {
	return func(yield func(Fragment) bool) {
		if v.filter == nil {
			for line := range v.content.All() {
				start := v.content.start(line.number - 1)
				if !yield(Fragment{view: v, start: start, end: start + len(line.Text())}) {
					return
				}
			}
			return
		}
		text := v.Text()
		for start := 0; start < len(text); {
			i := strings.IndexAny(text[start:], "\r\n")
			if i < 0 {
				yield(Fragment{view: v, start: start, end: len(text)})
				return
			}
			end := start + i
			if !yield(Fragment{view: v, start: start, end: end}) {
				return
			}
			start = end + 1
			if text[end] == '\r' && start < len(text) && text[start] == '\n' {
				start++
			}
		}
	}
}

// Format prints only the visible size.
func (v View) Format(f fmt.State, _ rune) { _, _ = fmt.Fprintf(f, "parser.View{bytes: %d}", v.Len()) }

// LogValue returns only the visible size.
func (v View) LogValue() slog.Value { return slog.GroupValue(slog.Int("bytes", v.Len())) }

// origin locates the first raw byte at visible offset pos and the next gap.
func (v View) origin(pos int) (raw, next int) {
	p := v.filter
	if p == nil {
		return pos, 0
	}
	i := sort.Search(len(p.positions), func(i int) bool { return p.positions[i] > pos })
	if i == 0 {
		return pos, 0
	}
	return p.removed[i-1].Span.end + (pos - p.positions[i-1]), i
}
