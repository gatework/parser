package parser

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"iter"
	"log/slog"
	"slices"
)

// Content is an immutable handle to one indexed source. Copies share storage
// safely, even when the original variable is reassigned. Its zero value is empty.
// Equality identifies the same source. Use Digest to compare different inputs.
type Content struct {
	src *source
}

// Keep the string behind a pointer: fmt can bypass a Formatter on unexported
// fields and fall back to recursively formatting structures for invalid verbs.
type source struct {
	text   *string
	ends   []int
	digest [sha256.Size]byte
}

var (
	_ fmt.Formatter  = Content{}
	_ slog.LogValuer = Content{}
)

// New indexes text without copying or decoding the source. LF, CRLF and CR end
// physical lines. The last terminator does not create an extra line.
// A failure returns the zero Content. ctx must be non-nil.
func New(ctx context.Context, text string, limits Limits) (Content, error) {
	b, err := newContentBuilder(ctx, limits)
	if err != nil {
		return Content{}, err
	}
	if len(text) > b.remaining() {
		return Content{}, joinFailure(b.byteLimit(len(text)), ctx.Err())
	}
	buf := make([]byte, min(scanChunk, len(text)))
	for b.offset < len(text) {
		n := copy(buf, text[b.offset:])
		if err := b.write(ctx, buf[:n]); err != nil {
			return Content{}, joinFailure(err, ctx.Err())
		}
	}
	return b.finish(ctx, text)
}

// Text returns the exact original bytes, including any credentials.
func (c Content) Text() string {
	if c.src == nil {
		return ""
	}
	return *c.src.text
}

// Format summarizes the source without printing its text.
func (c Content) Format(f fmt.State, _ rune) {
	_, _ = fmt.Fprintf(f, "parser.Content{lines: %d, bytes: %d, sha256: %x}", c.Len(), len(c.Text()), c.Digest())
}

// LogValue returns only source metadata.
func (c Content) LogValue() slog.Value {
	digest := c.Digest()
	return slog.GroupValue(
		slog.Int("lines", c.Len()),
		slog.Int("bytes", len(c.Text())),
		slog.String("sha256", hex.EncodeToString(digest[:])),
	)
}

// Len returns the physical line count.
func (c Content) Len() int {
	if c.src == nil {
		return 0
	}
	return len(c.src.ends)
}

// Line returns a one-based physical line, or false for an invalid number.
func (c Content) Line(number int) (Line, bool) {
	if number < 1 || number > c.Len() {
		return Line{}, false
	}
	return Line{content: c, number: number}, true
}

// Span returns the original bytes of the inclusive one-based line interval
// [first,last], including original line endings. It shares the source storage.
func (c Content) Span(first, last int) (string, bool) {
	if first < 1 || last < first || last > c.Len() {
		return "", false
	}
	return c.Text()[c.start(first-1):c.src.ends[last-1]], true
}

// Bytes selects the zero-based, half-open raw interval [start,end).
// Empty intervals at valid offsets, including EOF, are allowed.
func (c Content) Bytes(start, end int) (Span, bool) {
	if start < 0 || end < start || end > len(c.Text()) {
		return Span{}, false
	}
	return Span{content: c, start: start, end: end}, true
}

// LineAt finds a line by raw byte offset, including the line's ending.
// EOF has no line. Lookup takes logarithmic time in the line count.
func (c Content) LineAt(offset int) (Line, bool) {
	if offset < 0 || offset >= len(c.Text()) {
		return Line{}, false
	}
	i, _ := slices.BinarySearch(c.src.ends, offset+1)
	return Line{content: c, number: i + 1}, true
}

// All returns a repeatable iterator over every physical line in source order.
func (c Content) All() iter.Seq[Line] {
	return func(yield func(Line) bool) {
		for i := range c.Len() {
			if !yield(Line{content: c, number: i + 1}) {
				return
			}
		}
	}
}

// Lines returns a new slice of all physical lines in source order.
func (c Content) Lines() []Line {
	lines := make([]Line, c.Len())
	for i := range lines {
		lines[i] = Line{content: c, number: i + 1}
	}
	return lines
}

// Digest returns the SHA-256 digest of the complete original source.
func (c Content) Digest() [sha256.Size]byte {
	if c.src == nil {
		return sha256.Sum256(nil)
	}
	return c.src.digest
}

// Cursor creates an independent reader at the head with no marks.
func (c Content) Cursor() *Cursor { return newCursor(c) }

// View returns the unfiltered source as a view without allocating.
func (c Content) View() View { return View{content: c} }

// start resolves a known valid zero-based line index.
func (c Content) start(i int) int {
	if i == 0 {
		return 0
	}
	return c.src.ends[i-1]
}
