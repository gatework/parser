package parser

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
)

// ErrInvalidReader indicates a nil reader or an invalid read count.
var ErrInvalidReader = errors.New("parser: invalid reader")

// Read indexes r up to bare io.EOF, reading at most MaxBytes+1 bytes and
// stopping at the first chunk containing an excess line. Any failure returns
// zero Content. Reader errors remain accessible through errors.Is/As without
// including their messages in the returned error. Read does not close r.
// ctx must be non-nil. Cancellation cannot interrupt a blocked Read.
func Read(ctx context.Context, r io.Reader, limits Limits) (Content, error) {
	b, err := newContentBuilder(ctx, limits)
	if err != nil {
		return Content{}, err
	}
	if r == nil {
		return Content{}, ErrInvalidReader
	}
	var data chunks
	empty := 0
	for {
		if err := ctx.Err(); err != nil {
			return Content{}, err
		}
		p := data.buffer(b.remaining())
		n, readErr := r.Read(p)
		failure := readFailure(readErr)
		if n < 0 || n > len(p) {
			return Content{}, joinFailure(ErrInvalidReader, failure, ctx.Err())
		}
		if n > 0 {
			if err := b.write(ctx, p[:n]); err != nil {
				return Content{}, joinFailure(err, failure, ctx.Err())
			}
			data.used += n
			empty = 0
		} else {
			empty++
		}
		if failure != nil {
			return Content{}, joinFailure(failure, ctx.Err())
		}
		if err := ctx.Err(); err != nil {
			return Content{}, err
		}
		if readErr == io.EOF {
			return data.finish(ctx, &b)
		}
		if empty >= 100 {
			return Content{}, joinFailure(readFailure(io.ErrNoProgress), ctx.Err())
		}
	}
}

// chunks fills owned blocks directly. No growth copies previously read data.
// Block sizes double up to 4 MiB and each Read is still at most scanChunk.
type chunks struct {
	full  [][]byte
	last  []byte
	used  int
	probe [1]byte
}

func (d *chunks) buffer(remaining int) []byte {
	if remaining == 0 {
		return d.probe[:]
	}
	if d.used == len(d.last) {
		if d.used != 0 {
			d.full = append(d.full, d.last)
		}
		d.last = make([]byte, min(remaining, max(4096, min(2*d.used, 4<<20))))
		d.used = 0
	}
	n := min(len(d.last)-d.used, scanChunk)
	return d.last[d.used : d.used+n : d.used+n]
}

func (d *chunks) finish(ctx context.Context, b *contentBuilder) (Content, error) {
	if len(d.full) == 0 {
		return b.finish(ctx, string(d.last[:d.used]))
	}
	var text strings.Builder
	text.Grow(b.offset)
	for _, block := range append(d.full, d.last[:d.used]) {
		for len(block) > 0 {
			if err := ctx.Err(); err != nil {
				return Content{}, err
			}
			n := min(len(block), scanChunk)
			text.Write(block[:n])
			block = block[n:]
		}
	}
	return b.finish(ctx, text.String())
}

// Keep the cause accessible through Unwrap only. When a caller embeds an
// error in a private field, fmt can bypass Format for verbs such as %s and
// recursively print an error's fields. It cannot inspect a closure.
type readerError struct{ cause func() error }

func (e *readerError) Error() string              { return "parser: read source failed" }
func (e *readerError) Unwrap() error              { return e.cause() }
func (e *readerError) Format(f fmt.State, _ rune) { _, _ = io.WriteString(f, e.Error()) }

func readFailure(err error) error {
	if err == nil || err == io.EOF { //nolint:errorlint // Wrapped EOF is a failed read.
		return nil
	}
	return &readerError{cause: func() error { return err }}
}

// joinFailure keeps every error observed at the same time inspectable through
// errors.Is/As. It omits nil causes and causes err already contains, and
// returns err itself when nothing else was observed.
func joinFailure(err error, causes ...error) error {
	errs := []error{err}
	for _, cause := range causes {
		if cause != nil && !errors.Is(err, cause) {
			errs = append(errs, cause)
		}
	}
	if len(errs) == 1 {
		return err
	}
	return errors.Join(errs...)
}
