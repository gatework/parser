package table

import (
	"context"
	"math"
	"strings"
	"unicode/utf8"

	"github.com/gatework/parser"
)

// Columns is the immutable layout of one page. A zero value has no columns.
type Columns struct {
	starts    []int
	count     int
	separated bool
}

// Len returns the number of columns.
func (c Columns) Len() int { return c.count }

// Start returns the zero-based start of column i in bytes or, with Width,
// display units. It returns false for whitespace layouts and invalid indexes.
func (c Columns) Start(i int) (int, bool) {
	if i < 0 || i >= len(c.starts) {
		return 0, false
	}
	return c.starts[i], true
}

func (c Columns) split(ctx context.Context, line parser.Fragment, width func(rune) int) ([]Cell, parser.Code, error) {
	if len(c.starts) == 0 {
		cells, code := fields(line, c.count)
		return cells, code, nil
	}
	text := line.Text()
	starts := c.starts
	if width != nil {
		var code parser.Code
		var err error
		starts, code, err = byteStarts(ctx, text, c.starts, width)
		if code != "" || err != nil {
			return nil, code, err
		}
	}
	if len(text) < starts[len(starts)-1] {
		return nil, CodeShortRow, nil
	}
	if strings.Trim(text[:starts[0]], " \t") != "" {
		return nil, CodeMisaligned, nil
	}
	if c.separated {
		// An inferred boundary cutting through a word usually means the
		// device let the preceding column overflow. Do not guess its value.
		for _, i := range starts[1:] {
			if i < len(text) && !isSpace(text[i-1]) && !isSpace(text[i]) {
				return nil, CodeMisaligned, nil
			}
		}
	}
	cells := make([]Cell, len(starts))
	for i, start := range starts {
		end := len(text)
		if i+1 < len(starts) {
			end = starts[i+1]
		}
		cells[i].first = trimmed(line, start, end)
	}
	return cells, "", nil
}

func fields(line parser.Fragment, n int) ([]Cell, parser.Code) {
	text := line.Text()
	// Even the narrowest valid row needs n bytes and n-1 separators.
	if n > len(text)/2+len(text)%2 {
		return nil, CodeShortRow
	}
	cells := make([]Cell, 0, min(8, n))
	for i := 0; len(cells) < n; {
		for i < len(text) && isSpace(text[i]) {
			i++
		}
		if i == len(text) {
			return nil, CodeShortRow
		}
		start := i
		if len(cells) == n-1 {
			i = len(text)
		} else {
			for i < len(text) && !isSpace(text[i]) {
				i++
			}
		}
		cells = append(cells, Cell{first: trimmed(line, start, i)})
	}
	return cells, ""
}

func trimmed(line parser.Fragment, start, end int) parser.Fragment {
	text := line.Text()
	for start < end && isSpace(text[start]) {
		start++
	}
	for end > start && isSpace(text[end-1]) {
		end--
	}
	part, _ := line.Slice(start, end)
	return part
}

func (s Schema) layout(ctx context.Context, text string, starts []int) (Columns, parser.Code, error) {
	switch {
	case s.Fields > 0:
		return Columns{count: s.Fields}, "", nil
	case len(s.Starts) > 0:
		return Columns{starts: s.Starts, count: len(s.Starts)}, "", nil
	case s.Width != nil:
		if !utf8.ValidString(text) {
			return Columns{}, CodeMisaligned, nil
		}
		at, col, checked := 0, 0, -4096
		for i, r := range text {
			if i-checked >= 4096 {
				if err := ctx.Err(); err != nil {
					return Columns{}, "", err
				}
				checked = i
			}
			if at < len(starts) && i == starts[at] {
				if at > 0 && col <= starts[at-1] {
					return Columns{}, CodeMisaligned, nil
				}
				starts[at] = col
				at++
			}
			w := s.Width(r)
			if w < 0 || w > math.MaxInt-col {
				return Columns{}, CodeMisaligned, nil
			}
			col += w
		}
		if at != len(starts) {
			return Columns{}, CodeMisaligned, nil
		}
	}
	return Columns{starts: starts, count: len(starts), separated: true}, "", nil
}

// byteStarts translates increasing column positions in one pass. A zero-width
// combining mark stays with the preceding character at a boundary.
func byteStarts(ctx context.Context, text string, starts []int, width func(rune) int) ([]int, parser.Code, error) {
	if !utf8.ValidString(text) {
		return nil, CodeMisaligned, nil
	}
	out := make([]int, 0, min(len(starts), len(text)+1))
	col, checked := 0, -4096
	for i, r := range text {
		if i-checked >= 4096 {
			if err := ctx.Err(); err != nil {
				return nil, "", err
			}
			checked = i
		}
		w := width(r)
		if w < 0 || w > math.MaxInt-col {
			return nil, CodeMisaligned, nil
		}
		if len(out) < len(starts) && col == starts[len(out)] && (w > 0 || i == 0) {
			out = append(out, i)
		}
		col += w
		if len(out) < len(starts) && col > starts[len(out)] {
			return nil, CodeMisaligned, nil
		}
	}
	if len(out) < len(starts) && col == starts[len(out)] {
		out = append(out, len(text))
	}
	if len(out) != len(starts) {
		return nil, CodeShortRow, nil
	}
	return out, "", nil
}
