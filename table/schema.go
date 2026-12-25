package table

import (
	"fmt"
	"slices"
	"strings"

	"github.com/gatework/parser"
)

// Schema defines a table layout. At most one of Ruler, Starts and Fields may
// be set. Without one, the header labels themselves determine column starts.
// Without Headers, the layout starts at the first ruler or data line.
//
// Callbacks run synchronously. They should be deterministic and fast.
// Parse copies the labels and positions before invoking any callbacks.
type Schema struct {
	// Headers lists accepted layouts, each an ordered set of exact,
	// case-sensitive labels. Spaces and tabs separate labels. A label may
	// contain internal spaces. A different layout starts a new table.
	// A leading whole label found at the start of a layout is reserved for
	// headers. A mismatch in the remaining labels invalidates the page.
	Headers [][]string
	// IsHeader optionally flags an unrecognized header even when its first
	// label changed. It runs only after a failed match against Headers.
	// A match suspends the current layout until a known header appears.
	IsHeader func(line parser.Fragment) bool
	// Ruler specifies an ASCII marker whose runs start columns, e.g. '-'.
	// With Headers, require a ruler after each matching header.
	Ruler byte
	// Starts gives strictly increasing, zero-based fixed column positions.
	// These can split packed values. Header and ruler layouts require a
	// space or tab on either side of a boundary between nonempty values.
	Starts []int
	// Fields splits rows on ASCII spaces and tabs. The final field takes the
	// remainder of the row, preserving its internal whitespace.
	Fields int
	// Width gives the display width of a rune for fixed layouts. By default
	// positions count bytes. A negative width, invalid UTF-8 in display mode,
	// or a column boundary inside a wide character makes alignment uncertain.
	Width func(rune) int
	// Skip excludes a line, such as a page banner, without ending the table.
	// End runs next and closes a table. It defaults to a blank line.
	Skip func(line parser.Fragment) bool
	End  func(line parser.Fragment) bool
	// Continuation identifies an extra line for one zero-based column of the
	// preceding valid row. Its trimmed text extends that cell.
	Continuation func(line parser.Fragment) (column int, ok bool)
	// Options controls strictness and resource limits. MaxItems bounds
	// layout entries, cells and continuation fragments per parse.
	Options parser.Options
}

func (s Schema) validated() (Schema, error) {
	if err := s.Options.Validate(); err != nil {
		return Schema{}, err
	}
	modes := 0
	if s.Fields > 0 {
		modes++
	}
	if len(s.Starts) != 0 {
		modes++
	}
	if s.Ruler != 0 {
		modes++
	}
	if modes > 1 || modes == 0 && len(s.Headers) == 0 {
		return Schema{}, fmt.Errorf("%w: table layout must be unambiguous", parser.ErrInvalidRules)
	}
	if s.IsHeader != nil && len(s.Headers) == 0 {
		return Schema{}, fmt.Errorf("%w: header predicate requires known headers", parser.ErrInvalidRules)
	}
	if s.Fields < 0 || s.Fields > 0 && s.Width != nil {
		return Schema{}, fmt.Errorf("%w: invalid whitespace layout", parser.ErrInvalidRules)
	}
	if s.Ruler != 0 && (s.Ruler < '!' || s.Ruler > '~') {
		return Schema{}, fmt.Errorf("%w: invalid ruler marker", parser.ErrInvalidRules)
	}
	if err := s.Options.CheckItems(max(len(s.Starts), s.Fields, len(s.Headers))); err != nil {
		return Schema{}, err
	}
	for i, start := range s.Starts {
		if start < 0 || i > 0 && start <= s.Starts[i-1] {
			return Schema{}, fmt.Errorf("%w: invalid column positions", parser.ErrInvalidRules)
		}
	}
	headers, err := s.validatedHeaders()
	if err != nil {
		return Schema{}, err
	}
	s.Headers = headers
	s.Starts = slices.Clone(s.Starts)
	return s, nil
}

func (s Schema) validatedHeaders() ([][]string, error) {
	headers := make([][]string, len(s.Headers))
	seen := make(map[string]bool, len(headers))
	count := 0
	for i, labels := range s.Headers {
		if cols := max(len(s.Starts), s.Fields); len(labels) == 0 || cols > 0 && len(labels) != cols {
			return nil, fmt.Errorf("%w: inconsistent table header", parser.ErrInvalidRules)
		}
		count += len(labels)
		if err := s.Options.CheckItems(count); err != nil {
			return nil, err
		}
		for _, label := range labels {
			if label == "" || strings.Trim(label, " \t") != label || strings.ContainsAny(label, "\r\n") {
				return nil, fmt.Errorf("%w: invalid table label", parser.ErrInvalidRules)
			}
		}
		key := strings.Join(labels, " ")
		if seen[key] {
			return nil, fmt.Errorf("%w: duplicate table layout", parser.ErrInvalidRules)
		}
		seen[key] = true
		headers[i] = slices.Clone(labels)
	}
	return headers, nil
}

// header matches all labels, anchored at both ends. A row starting with the
// first whole label but not matching any layout is an unknown header.
func (s Schema) header(text string) (variant int, starts []int, candidate bool) {
	if len(s.Headers) == 0 {
		return -1, nil, false
	}
	trimmed := strings.TrimLeft(text, " \t")
	for i, labels := range s.Headers {
		if !hasLabel(trimmed, labels[0]) {
			continue
		}
		candidate = true
		rest := trimmed
		starts = nil
		for _, label := range labels {
			if !hasLabel(rest, label) {
				break
			}
			starts = append(starts, len(text)-len(rest))
			rest = strings.TrimLeft(rest[len(label):], " \t")
		}
		if rest == "" && len(starts) == len(labels) {
			return i, starts, true
		}
	}
	return -1, nil, candidate
}

func hasLabel(text, label string) bool {
	rest, found := strings.CutPrefix(text, label)
	return found && (rest == "" || isSpace(rest[0]))
}

func isSpace(b byte) bool { return b == ' ' || b == '\t' }
