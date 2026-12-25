package parser

import (
	"context"
	"crypto/sha256"
	"hash"
)

const scanChunk = 32 << 10

// contentBuilder performs ingestion: it enforces Limits, partitions physical
// lines and computes the digest while a source arrives in contiguous pieces.
// It never retains source text; the caller owns the bytes and passes the
// complete text to finish. A CR completes a physical line immediately; an LF
// at the start of the next piece extends that ending instead of starting
// another line.
type contentBuilder struct {
	limits Limits
	ends   []int
	offset int
	hasCR  bool
	digest hash.Hash
}

// newContentBuilder checks ctx before validating limits, so a cancelled
// context wins over invalid limits. It returns a value so that callers can
// keep the builder off the heap.
func newContentBuilder(ctx context.Context, limits Limits) (contentBuilder, error) {
	if err := ctx.Err(); err != nil {
		return contentBuilder{}, err
	}
	limits, err := limits.normalized()
	if err != nil {
		return contentBuilder{}, err
	}
	return contentBuilder{limits: limits, ends: []int{}, digest: sha256.New()}, nil
}

// remaining returns the number of bytes still accepted by the byte limit.
func (b *contentBuilder) remaining() int { return b.limits.MaxBytes - b.offset }

func (b *contentBuilder) byteLimit(n int) error {
	return &LimitError{Resource: ResourceBytes, Limit: b.limits.MaxBytes, Observed: b.offset + n}
}

// write accepts one bounded non-empty piece. Check the byte probe before
// cancellation, so concurrently observed failures remain inspectable.
func (b *contentBuilder) write(ctx context.Context, piece []byte) error {
	if len(piece) > b.remaining() {
		return b.byteLimit(len(piece))
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := b.index(piece); err != nil {
		return err
	}
	_, _ = b.digest.Write(piece) // hash.Hash.Write never returns an error.
	return nil
}

// index records the line endings in text, which starts at b.offset.
func (b *contentBuilder) index(text []byte) error {
	base := b.offset
	b.offset += len(text)
	i := 0
	if b.hasCR {
		if text[0] == '\n' {
			b.ends[len(b.ends)-1]++
			i++
		}
		b.hasCR = false
	}
	if i < len(text) && len(b.ends) == b.limits.MaxLines {
		return b.lineLimitError()
	}
	for ; i < len(text); i++ {
		if text[i] != '\n' && text[i] != '\r' {
			continue
		}
		if text[i] == '\r' {
			if i+1 == len(text) {
				b.hasCR = true
			} else if text[i+1] == '\n' {
				i++
			}
		}
		b.appendEnd(base + i + 1)
		if i+1 < len(text) && len(b.ends) == b.limits.MaxLines {
			return b.lineLimitError()
		}
	}
	return nil
}

// appendEnd bounds geometric growth by the configured line budget. A string
// consisting of one long line should never preallocate MaxLines entries.
func (b *contentBuilder) appendEnd(end int) {
	if len(b.ends) == cap(b.ends) {
		n := len(b.ends)
		size := n + min(max(n, 8), b.limits.MaxLines-n)
		ends := make([]int, n, size)
		copy(ends, b.ends)
		b.ends = ends
	}
	b.ends = append(b.ends, end)
}

func (b *contentBuilder) lineLimitError() error {
	return &LimitError{Resource: ResourceLines, Limit: b.limits.MaxLines, Observed: b.limits.MaxLines + 1}
}

// finish closes the final unterminated line and returns the Content for text,
// which must be exactly the bytes written. Cancellation is checked last so
// that a context cancelled during ingestion never yields a Content.
func (b *contentBuilder) finish(ctx context.Context, text string) (Content, error) {
	last := 0
	if len(b.ends) > 0 {
		last = b.ends[len(b.ends)-1]
	}
	if last < b.offset {
		b.appendEnd(b.offset)
	}
	// Keep the string header and index in one allocation, while leaving the
	// text outside the source struct traversed by fmt (see source).
	storage := &struct {
		index source
		text  string
	}{text: text}
	content := &storage.index
	content.text = &storage.text
	content.ends = b.ends
	b.digest.Sum(content.digest[:0])
	if err := ctx.Err(); err != nil {
		return Content{}, err
	}
	return Content{src: content}, nil
}
