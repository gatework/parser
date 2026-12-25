package field

import (
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	"github.com/gatework/parser"
)

// LabelTable resolves aliases to canonical names. Copies share an immutable
// index safe for concurrent lookups. The zero value recognizes no labels.
type LabelTable struct {
	// A closure keeps the index opaque even in unexported fields where
	// fmt cannot call Format. Names are shared immutable string pointers.
	find func(string) *string
	size int
}

// Compile indexes field names and their aliases. Matching ignores ASCII case
// and collapses runs of spaces and tabs. Empty names and ambiguous aliases
// are invalid. The table is independent of its input after construction.
func Compile(labels map[string][]string) (LabelTable, error) {
	index := make(map[string]*string, len(labels))
	for _, name := range slices.Sorted(maps.Keys(labels)) {
		if err := addLabel(index, &name, name); err != nil {
			return LabelTable{}, err
		}
		for _, alias := range labels[name] {
			if err := addLabel(index, &name, alias); err != nil {
				return LabelTable{}, err
			}
		}
	}
	return LabelTable{
		find: func(label string) *string { return index[normalize(label)] },
		size: len(index),
	}, nil
}

// Lookup resolves a label to its canonical name.
func (t LabelTable) Lookup(label string) (string, bool) {
	if name := t.resolve(label); name != nil {
		return *name, true
	}
	return "", false
}

// Format reports the number of indexed spellings.
func (t LabelTable) Format(f fmt.State, _ rune) {
	_, _ = fmt.Fprintf(f, "field.LabelTable{spellings: %d}", t.size)
}

func (t LabelTable) resolve(label string) *string {
	if t.find == nil {
		return nil
	}
	return t.find(label)
}

// ConflictError reports a spelling assigned to two distinct names. Diagnostic
// text omits the spelling. Use Alias and Names to examine the conflicting rules.
type ConflictError struct {
	alias *string
	names [2]*string
}

// Error reports the rule violation.
func (e *ConflictError) Error() string { return "field: ambiguous label" }

// Unwrap enables errors.Is(err, parser.ErrInvalidRules).
func (e *ConflictError) Unwrap() error { return parser.ErrInvalidRules }

// Alias returns the spelling that caused the collision.
func (e *ConflictError) Alias() string {
	if e.alias == nil {
		return ""
	}
	return *e.alias
}

// Names returns the conflicting canonical names in lexicographic order.
func (e *ConflictError) Names() [2]string {
	if e.names[0] == nil {
		return [2]string{}
	}
	return [2]string{*e.names[0], *e.names[1]}
}

// Format keeps rule text out of formatted errors.
func (e *ConflictError) Format(f fmt.State, _ rune) {
	_, _ = io.WriteString(f, e.Error())
}

// SplitLabel splits at the first literal separator. It trims surrounding
// spaces and tabs and preserves the remaining value verbatim. A missing or
// empty separator or empty label returns false. An empty value is valid.
func SplitLabel(line parser.Fragment, separator string) (label, value parser.Fragment, ok bool) {
	if separator == "" {
		return parser.Fragment{}, parser.Fragment{}, false
	}
	s := line.Text()
	i := strings.Index(s, separator)
	if i < 0 {
		return parser.Fragment{}, parser.Fragment{}, false
	}
	left, _ := line.Slice(0, i)
	label = trim(left)
	if label.Text() == "" {
		return parser.Fragment{}, parser.Fragment{}, false
	}
	right, _ := line.Slice(i+len(separator), len(s))
	return label, trim(right), true
}

func trim(f parser.Fragment) parser.Fragment {
	s := f.Text()
	left := strings.TrimLeft(s, " \t")
	start := len(s) - len(left)
	part, _ := f.Slice(start, start+len(strings.TrimRight(left, " \t")))
	return part
}

func addLabel(index map[string]*string, name *string, alias string) error {
	key := normalize(alias)
	if key == "" || strings.ContainsAny(key, "\r\n") {
		return fmt.Errorf("%w: invalid field label", parser.ErrInvalidRules)
	}
	if prior, ok := index[key]; ok && prior != name {
		return &ConflictError{alias: &alias, names: [2]*string{prior, name}}
	}
	index[key] = name
	return nil
}

func normalize(label string) string {
	label = strings.Trim(label, " \t")
	var b strings.Builder
	b.Grow(len(label))
	space := false
	for i := range len(label) {
		c := label[i]
		if c == ' ' || c == '\t' {
			space = true
			continue
		}
		if space {
			b.WriteByte(' ')
			space = false
		}
		if 'A' <= c && c <= 'Z' {
			c += 'a' - 'A'
		}
		b.WriteByte(c)
	}
	return b.String()
}
