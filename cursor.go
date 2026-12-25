package parser

import (
	"errors"
	"fmt"
	"iter"
	"log/slog"
	"strings"
)

var (
	// ErrLineRange indicates a line number, interval or position outside the
	// cursor's source.
	ErrLineRange = errors.New("parser: line out of range")
	// ErrCheckpoint indicates an uninitialized or foreign checkpoint.
	ErrCheckpoint = errors.New("parser: invalid checkpoint")
)

// Cursor owns a read position and per-line parsed flags. The zero value is an
// empty cursor. A Cursor must not be copied after first use or used concurrently.
// Reading, rewinding and restoring never change parsed flags.
type Cursor struct {
	noCopy   noCopy
	content  Content
	flags    marks
	position int
	id       *byte
}

func newCursor(content Content) *Cursor {
	return &Cursor{content: content, flags: newMarks(content.Len())}
}

// noCopy lets go vet identify accidental copies of a stateful Cursor.
type noCopy struct{}

func (*noCopy) Lock()   {}
func (*noCopy) Unlock() {}

// Next returns the next physical line, including parsed and empty lines.
// At EOF it returns a zero Line and false without changing position.
func (c *Cursor) Next() (Line, bool) {
	line, ok := c.Peek()
	if ok {
		c.position++
	}
	return line, ok
}

// Peek returns the next physical line without advancing the cursor.
func (c *Cursor) Peek() (Line, bool) {
	return c.content.Line(c.position + 1)
}

// NextUnparsed returns the next unparsed line, including empty lines, advancing
// past it. Parsed lines are skipped. No line's parsed flag is changed.
func (c *Cursor) NextUnparsed() (Line, bool) {
	i := c.flags.nextUnparsed(c.position, c.content.Len())
	if i == c.content.Len() {
		c.position = i
		return Line{}, false
	}
	c.position = i + 1
	return c.content.Line(i + 1)
}

// Position returns the zero-based index of the next physical line.
// At EOF it equals the source's line count.
func (c *Cursor) Position() int { return c.position }

// Seek moves to a zero-based position in [0, Len], the same domain as
// [Cursor.Position]; Len is EOF. Seeking to line.Number()-1 makes line the next
// one read, for example after [Content.LineAt]. An invalid position returns
// ErrLineRange without changing position. Parsed flags are unchanged.
func (c *Cursor) Seek(position int) error {
	if position < 0 || position > c.content.Len() {
		return fmt.Errorf("%w: position %d", ErrLineRange, position)
	}
	c.position = position
	return nil
}

// Content returns the source this cursor reads, or an empty value for the zero Cursor.
func (c *Cursor) Content() Content { return c.content }

// Prev moves back one physical line, returning false if already at the head.
// It does not search for the previous unparsed line or undo any parsed flag.
func (c *Cursor) Prev() bool {
	if c.position == 0 {
		return false
	}
	c.position--
	return true
}

// Rewind moves to the head, preserving all parsed flags.
func (c *Cursor) Rewind() { c.position = 0 }

// Checkpoint saves the current read position.
func (c *Cursor) Checkpoint() Checkpoint {
	if c.id == nil {
		c.id = new(byte)
	}
	return Checkpoint{id: c.id, position: c.position}
}

// Restore restores a position saved by this cursor without changing parsed
// flags. An invalid checkpoint returns ErrCheckpoint without changing position.
func (c *Cursor) Restore(checkpoint Checkpoint) error {
	if checkpoint.id == nil || checkpoint.id != c.id {
		return ErrCheckpoint
	}
	if checkpoint.position < 0 || checkpoint.position > c.content.Len() {
		return ErrCheckpoint
	}
	c.position = checkpoint.position
	return nil
}

// SetParsed changes the flag for a one-based line number. Repeating a value is
// harmless; false makes the line available to a later NextUnparsed scan.
// The read position is unchanged, including when the number is invalid.
func (c *Cursor) SetParsed(number int, parsed bool) error {
	if number < 1 || number > c.content.Len() {
		return fmt.Errorf("%w: %d", ErrLineRange, number)
	}
	c.flags.setRange(number-1, number, parsed)
	return nil
}

// SetParsedRange sets the flags in the inclusive, one-based [first, last]
// interval. It validates the entire interval before changing any flags.
// An empty, reversed or out-of-bounds interval returns ErrLineRange. Position is
// unchanged, and the cursor's single-goroutine ownership still applies.
func (c *Cursor) SetParsedRange(first, last int, parsed bool) error {
	if first < 1 || last < first || last > c.content.Len() {
		return fmt.Errorf("%w: range [%d, %d]", ErrLineRange, first, last)
	}
	c.flags.setRange(first-1, last, parsed)
	return nil
}

// IsParsed reports the flag for a one-based line number, or ErrLineRange if
// invalid.
func (c *Cursor) IsParsed(number int) (bool, error) {
	if number < 1 || number > c.content.Len() {
		return false, fmt.Errorf("%w: %d", ErrLineRange, number)
	}
	return c.flags.isParsed(number - 1), nil
}

// UnparsedCount returns the number of unparsed lines in constant time. It is
// zero when every line has been parsed.
func (c *Cursor) UnparsedCount() int { return c.flags.unparsed }

// Unparsed returns an iterator over unparsed lines, independent of position.
// Each traversal examines the current flags in source order. Flag changes in
// the loop affect lines not yet visited; earlier lines are not revisited until
// the next traversal. The iterator never changes position or flags itself.
func (c *Cursor) Unparsed() iter.Seq[Line] {
	return func(yield func(Line) bool) {
		for i := range c.flags.unparsedIndexes() {
			line, _ := c.content.Line(i + 1)
			if !yield(line) {
				return
			}
		}
	}
}

// UnparsedLines returns a new slice of all unparsed lines in source order,
// independent of the read position. It includes unparsed empty lines.
func (c *Cursor) UnparsedLines() []Line {
	lines := make([]Line, 0, c.flags.unparsed)
	for i := range c.flags.unparsedIndexes() {
		line, _ := c.content.Line(i + 1)
		lines = append(lines, line)
	}
	return lines
}

// UnparsedText joins the Raw bytes of every unparsed line in source order.
// It neither changes position nor introduces or normalizes line endings.
func (c *Cursor) UnparsedText() string {
	size := 0
	for lo, hi := range c.flags.unparsedRuns() {
		start := c.content.start(lo)
		size += c.content.src.ends[hi-1] - start
	}
	var text strings.Builder
	text.Grow(size)
	for lo, hi := range c.flags.unparsedRuns() {
		start := c.content.start(lo)
		text.WriteString(c.content.Text()[start:c.content.src.ends[hi-1]])
	}
	return text.String()
}

// Format reports only the position and remaining line count.
func (c *Cursor) Format(f fmt.State, _ rune) {
	_, _ = fmt.Fprintf(f, "parser.Cursor{position: %d, unparsed: %d}", c.position, c.UnparsedCount())
}

// LogValue reports only the position and remaining line count.
func (c *Cursor) LogValue() slog.Value {
	return slog.GroupValue(slog.Int("position", c.position), slog.Int("unparsed", c.UnparsedCount()))
}

// Checkpoint is a saved position belonging to one Cursor. Its zero value is
// invalid. It contains no snapshot of parsed flags and can be restored repeatedly.
type Checkpoint struct {
	id       *byte
	position int
}
