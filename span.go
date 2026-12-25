package parser

import (
	"fmt"
	"log/slog"
)

// Span identifies a half-open byte range in one original Content.
// The zero value is empty. Use Content.Bytes or Line.Span to obtain a span.
type Span struct {
	content    Content
	start, end int
}

// Content returns the original source.
func (s Span) Content() Content { return s.content }

// StartByte returns the first raw byte offset, inclusive.
func (s Span) StartByte() int { return s.start }

// EndByte returns the raw byte offset just beyond the span.
func (s Span) EndByte() int { return s.end }

// Text returns the exact bytes, including any line endings.
func (s Span) Text() string { return s.content.Text()[s.start:s.end] }

// LineNumber returns the physical line of the first byte, or zero at EOF.
func (s Span) LineNumber() int {
	line, _ := s.content.LineAt(s.start)
	return line.Number()
}

// Format prints only offsets.
func (s Span) Format(f fmt.State, _ rune) {
	_, _ = fmt.Fprintf(f, "parser.Span[%d,%d)", s.start, s.end)
}

// LogValue returns only offsets.
func (s Span) LogValue() slog.Value {
	return slog.GroupValue(slog.Int("start", s.start), slog.Int("end", s.end))
}
