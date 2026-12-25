package parser

import (
	"fmt"
	"log/slog"
	"strings"
)

// Line is an immutable physical line. The zero value has number zero and
// empty text. A line retains its source. Clone small strings for long-term use.
type Line struct {
	content Content
	number  int
}

// Number returns the one-based physical line number.
func (l Line) Number() int { return l.number }

// Span returns the original byte range, including the line ending.
func (l Line) Span() Span {
	if l.number == 0 {
		return Span{}
	}
	return Span{content: l.content, start: l.content.start(l.number - 1), end: l.content.src.ends[l.number-1]}
}

// Raw returns the original bytes including the line ending.
func (l Line) Raw() string {
	if l.number == 0 {
		return ""
	}
	return (*l.content.src.text)[l.content.start(l.number-1):l.content.src.ends[l.number-1]]
}

// Text removes only the original LF, CRLF or CR ending.
func (l Line) Text() string { return trimEnding(l.Raw()) }

// Format prints the line number and byte range without its text.
func (l Line) Format(f fmt.State, _ rune) {
	s := l.Span()
	_, _ = fmt.Fprintf(f, "parser.Line{number: %d, bytes: [%d,%d)}", l.number, s.start, s.end)
}

// LogValue returns only physical line metadata.
func (l Line) LogValue() slog.Value {
	s := l.Span()
	return slog.GroupValue(slog.Int("line", l.number), slog.Int("start", s.start), slog.Int("end", s.end))
}

func trimEnding(raw string) string {
	return strings.TrimSuffix(strings.TrimSuffix(raw, "\n"), "\r")
}
