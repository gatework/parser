package parser_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"
	"testing/iotest"
	"testing/synctest"

	"github.com/gatework/parser"
)

func TestRead(t *testing.T) {
	t.Parallel()
	const text = " \t中文\r\n\xff\nlast\r"
	tests := []struct {
		name string
		wrap func(io.Reader) io.Reader
	}{
		{name: "single bytes", wrap: iotest.OneByteReader},
		{name: "short reads", wrap: iotest.HalfReader},
		{name: "data with eof", wrap: iotest.DataErrReader},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			content, err := parser.Read(t.Context(), tt.wrap(strings.NewReader(text)), parser.Limits{MaxBytes: len(text)})
			if err != nil {
				t.Fatal(err)
			}
			if content.Text() != text || content.Len() != 3 {
				t.Fatal("chunked reads changed the content")
			}
		})
	}
}

type readFunc func([]byte) (int, error)

func (f readFunc) Read(p []byte) (int, error) { return f(p) }

func TestReadFailures(t *testing.T) {
	t.Parallel()
	errSource := errors.New("source failed")
	tests := []struct {
		name string
		r    io.Reader
		err  error
	}{
		{name: "nil", err: parser.ErrInvalidReader},
		{name: "immediate failure", r: iotest.ErrReader(errSource), err: errSource},
		{name: "data with failure", r: readFunc(func(p []byte) (int, error) {
			return copy(p, "partial"), errSource
		}), err: errSource},
		{name: "truncated input", r: readFunc(func(p []byte) (int, error) {
			return copy(p, "partial"), io.ErrUnexpectedEOF
		}), err: io.ErrUnexpectedEOF},
		{name: "negative read count", r: readFunc(func([]byte) (int, error) {
			return -1, nil
		}), err: parser.ErrInvalidReader},
		{name: "oversized read count", r: readFunc(func(p []byte) (int, error) {
			return len(p) + 1, nil
		}), err: parser.ErrInvalidReader},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			content, err := parser.Read(t.Context(), tt.r, parser.Limits{})
			if content != (parser.Content{}) || !errors.Is(err, tt.err) {
				t.Fatalf("content present = %v, error = %v, want %v", content != (parser.Content{}), err, tt.err)
			}
		})
	}
}

func TestReadProgress(t *testing.T) {
	t.Run("temporary empty reads", func(t *testing.T) {
		calls := 0
		r := readFunc(func(p []byte) (int, error) {
			calls++
			if calls <= 3 {
				return 0, nil
			}
			return copy(p, "ok"), io.EOF
		})
		content, err := parser.Read(t.Context(), r, parser.Limits{})
		if err != nil || content.Text() != "ok" {
			t.Fatalf("temporary empty read: %v", err)
		}
	})
	t.Run("no progress", func(t *testing.T) {
		calls := 0
		r := readFunc(func([]byte) (int, error) {
			calls++
			if calls > 100 {
				t.Fatal("reader kept retrying without progress")
			}
			return 0, nil
		})
		if content, err := parser.Read(t.Context(), r, parser.Limits{}); content != (parser.Content{}) || !errors.Is(err, io.ErrNoProgress) {
			t.Fatalf("no progress: content present = %v, error = %v", content != (parser.Content{}), err)
		}
	})
}

type trackedReader struct {
	reader   io.Reader
	bytes    int
	isClosed bool
}

func (r *trackedReader) Read(p []byte) (int, error) {
	n, err := r.reader.Read(p)
	r.bytes += n
	return n, err
}

func (r *trackedReader) Close() error {
	r.isClosed = true
	return nil
}

func TestReadOwnershipAndBound(t *testing.T) {
	for _, input := range []string{"abc", "abcdefgh"} {
		t.Run(input, func(t *testing.T) {
			r := &trackedReader{reader: strings.NewReader(input)}
			content, err := parser.Read(t.Context(), r, parser.Limits{MaxBytes: 3})
			if len(input) == 3 {
				if err != nil || content.Text() != input {
					t.Fatalf("exact limit: %v", err)
				}
			} else if content != (parser.Content{}) || !errors.Is(err, parser.ErrLimit) {
				t.Fatalf("oversize error = %v", err)
			}
			if r.bytes != min(len(input), 4) || r.isClosed {
				t.Fatalf("consumed %d bytes, closed = %v", r.bytes, r.isClosed)
			}
		})
	}
}

func TestIncrementalLineLimits(t *testing.T) {
	tests := []struct {
		name   string
		chunks []string
		limit  int
		want   string
		failAt int
	}{
		{name: "split crlf at limit", chunks: []string{"a\r", "\n"}, limit: 1, want: "a\r\n"},
		{name: "next line after split crlf", chunks: []string{"a\r", "\nb"}, limit: 1, failAt: 2},
		{name: "next line after cr", chunks: []string{"a\r", "b"}, limit: 1, failAt: 2},
		{name: "next line after lf", chunks: []string{"a\nb"}, limit: 1, failAt: 1},
		{name: "extra empty line", chunks: []string{"a\n", "\n"}, limit: 1, failAt: 2},
		{name: "empty crlf line", chunks: []string{"\r", "\n"}, limit: 1, want: "\r\n"},
		{name: "consecutive cr", chunks: []string{"a\r", "\r", "\n"}, limit: 2, want: "a\r\r\n"},
		{name: "unterminated", chunks: []string{"a\r", "\n", "b"}, limit: 2, want: "a\r\nb"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			calls := 0
			r := readFunc(func(p []byte) (int, error) {
				calls++
				if tt.failAt > 0 && calls > tt.failAt {
					t.Fatal("read continued after the first excess line was observed")
				}
				if calls > len(tt.chunks) {
					return 0, io.EOF
				}
				return copy(p, tt.chunks[calls-1]), nil
			})
			content, err := parser.Read(t.Context(), r, parser.Limits{MaxLines: tt.limit})
			if tt.failAt > 0 {
				limitErr, ok := errors.AsType[*parser.LimitError](err)
				if content != (parser.Content{}) || !ok || !errors.Is(err, parser.ErrLimit) {
					t.Fatalf("expected a structured line limit error, got %v", err)
				}
				if limitErr.Resource != parser.ResourceLines || limitErr.Limit != tt.limit || limitErr.Observed != tt.limit+1 {
					t.Fatalf("wrong observed limit: %+v", limitErr)
				}
				return
			}
			if err != nil || content.Text() != tt.want {
				t.Fatalf("incremental read failed: %v", err)
			}
			want := newContent(t, tt.want)
			if !slices.EqualFunc(content.Lines(), want.Lines(), sameLine) || content.Digest() != want.Digest() {
				t.Fatal("chunk boundaries changed the physical lines or digest")
			}
		})
	}
}

func TestLimitAndReadErrors(t *testing.T) {
	errSource := errors.New("source failed")
	for _, resource := range []parser.Resource{parser.ResourceBytes, parser.ResourceLines} {
		t.Run(string(resource), func(t *testing.T) {
			calls := 0
			limits := parser.Limits{MaxBytes: 1}
			if resource == parser.ResourceLines {
				limits = parser.Limits{MaxLines: 1}
			}
			r := readFunc(func(p []byte) (int, error) {
				calls++
				if resource == parser.ResourceLines {
					return copy(p, "a\nb"), errSource
				}
				if calls == 1 {
					return copy(p, "a"), nil
				}
				return copy(p, "b"), errSource
			})
			content, err := parser.Read(t.Context(), r, limits)
			if content != (parser.Content{}) || !errors.Is(err, errSource) || !errors.Is(err, parser.ErrLimit) {
				t.Fatalf("combined failure lost a cause: %v", err)
			}
			limitErr, ok := errors.AsType[*parser.LimitError](err)
			if !ok || limitErr.Resource != resource || limitErr.Limit != 1 || limitErr.Observed != 2 {
				t.Fatalf("wrong observed limit: %+v", limitErr)
			}
		})
	}
	if content, err := parser.New(t.Context(), "abcd", parser.Limits{MaxBytes: 2}); content != (parser.Content{}) {
		t.Fatal("oversized input returned content")
	} else if limitErr, ok := errors.AsType[*parser.LimitError](err); !ok || limitErr.Observed != 4 {
		t.Fatalf("known source size was not reported: %v", err)
	}
}

func TestReadWrappedEOF(t *testing.T) {
	errSource := errors.New("source failed")
	for _, readErr := range []error{fmt.Errorf("wrapped: %w", io.EOF), errors.Join(io.EOF, errSource)} {
		r := readFunc(func(p []byte) (int, error) { return copy(p, "partial"), readErr })
		content, err := parser.Read(t.Context(), r, parser.Limits{})
		if content != (parser.Content{}) || !errors.Is(err, readErr) {
			t.Fatalf("non-graceful eof accepted: %v", err)
		}
	}
}

// Cancel deterministically after enough cooperative checks to cross a chunk
// boundary. This exercises CPU cancellation without timing a goroutine race.
type cancelOnCheck struct {
	context.Context
	cancel    context.CancelFunc
	remaining int
}

func (c *cancelOnCheck) Err() error {
	c.remaining--
	if c.remaining == 0 {
		c.cancel()
	}
	return c.Context.Err()
}

func TestConstructionCancellation(t *testing.T) {
	t.Run("already canceled", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		r := readFunc(func([]byte) (int, error) {
			t.Fatal("pre-canceled operation read input")
			return 0, io.EOF
		})
		if content, err := parser.Read(ctx, r, parser.Limits{}); content != (parser.Content{}) || !errors.Is(err, context.Canceled) {
			t.Fatalf("pre-canceled read: %v", err)
		}
		if content, err := parser.New(ctx, "source", parser.Limits{}); content != (parser.Content{}) || !errors.Is(err, context.Canceled) {
			t.Fatalf("pre-canceled construction: %v", err)
		}
	})
	for _, name := range []string{"between chunks", "before publication"} {
		t.Run(name, func(t *testing.T) {
			base, cancel := context.WithCancel(t.Context())
			defer cancel()
			ctx := &cancelOnCheck{Context: base, cancel: cancel, remaining: 3}
			source := "short source"
			if name == "between chunks" {
				source = strings.Repeat("x", 256<<10)
			}
			content, err := parser.New(ctx, source, parser.Limits{})
			if content != (parser.Content{}) || !errors.Is(err, context.Canceled) {
				t.Fatalf("canceled source was published: %v", err)
			}
		})
	}
	t.Run("final read cancels", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		r := readFunc(func(p []byte) (int, error) {
			cancel()
			return copy(p, "last"), io.EOF
		})
		content, err := parser.Read(ctx, r, parser.Limits{})
		if content != (parser.Content{}) || !errors.Is(err, context.Canceled) {
			t.Fatalf("final-read cancellation lost: %v", err)
		}
	})
	t.Run("cancel limit and read error", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		errSource := errors.New("source failed")
		calls := 0
		r := readFunc(func(p []byte) (int, error) {
			calls++
			if calls == 1 {
				return copy(p, "a"), nil
			}
			cancel()
			return copy(p, "b"), errSource
		})
		content, err := parser.Read(ctx, r, parser.Limits{MaxBytes: 1})
		if content != (parser.Content{}) {
			t.Fatal("failed read exposed content")
		}
		for _, cause := range []error{context.Canceled, parser.ErrLimit, errSource} {
			if !errors.Is(err, cause) {
				t.Fatalf("combined failure lost %v: %v", cause, err)
			}
		}
	})
}

func TestReadCancellationKeepsReaderOwnership(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		started := make(chan struct{})
		release := make(chan struct{})
		done := make(chan error, 1)
		r := &trackedReader{reader: readFunc(func(p []byte) (int, error) {
			close(started)
			<-release
			return copy(p, "last"), io.EOF
		})}
		go func() {
			content, err := parser.Read(ctx, r, parser.Limits{})
			if content != (parser.Content{}) {
				err = errors.New("published canceled content")
			}
			done <- err
		}()
		<-started
		cancel()
		synctest.Wait()
		select {
		case err := <-done:
			t.Errorf("returned while the borrowed reader was still blocked: %v", err)
			close(release)
			return
		default:
		}
		close(release)
		if err := <-done; !errors.Is(err, context.Canceled) {
			t.Fatalf("cancellation not returned after read completed: %v", err)
		}
		if r.isClosed {
			t.Fatal("library closed its borrowed reader")
		}
	})
}
