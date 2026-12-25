package parser_test

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"testing"

	"github.com/gatework/parser"
)

func newContent(t *testing.T, text string) parser.Content {
	t.Helper()
	content, err := parser.New(t.Context(), text, parser.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	return content
}

func TestNew(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		input string
		raw   []string
		text  []string
	}{
		{name: "empty", raw: []string{}, text: []string{}},
		{name: "unterminated", input: "word", raw: []string{"word"}, text: []string{"word"}},
		{name: "lf", input: "a\nb\n", raw: []string{"a\n", "b\n"}, text: []string{"a", "b"}},
		{name: "crlf", input: "a\r\nb\r\n", raw: []string{"a\r\n", "b\r\n"}, text: []string{"a", "b"}},
		{name: "cr", input: "a\rb\r", raw: []string{"a\r", "b\r"}, text: []string{"a", "b"}},
		{
			name: "mixed endings", input: "a\r\nb\rc\nd",
			raw: []string{"a\r\n", "b\r", "c\n", "d"}, text: []string{"a", "b", "c", "d"},
		},
		{name: "empty lines", input: "\r\n\n\r", raw: []string{"\r\n", "\n", "\r"}, text: []string{"", "", ""}},
		{name: "consecutive cr", input: "a\r\r\n", raw: []string{"a\r", "\r\n"}, text: []string{"a", ""}},
		{name: "indentation", input: " \t a \t\n", raw: []string{" \t a \t\n"}, text: []string{" \t a \t"}},
		{
			name: "unicode and bom", input: "\ufeff中文\r\n🙂\n",
			raw: []string{"\ufeff中文\r\n", "🙂\n"}, text: []string{"\ufeff中文", "🙂"},
		},
		{
			name: "arbitrary bytes", input: "\xff\x00\n\xfe",
			raw: []string{"\xff\x00\n", "\xfe"}, text: []string{"\xff\x00", "\xfe"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			content := newContent(t, tt.input)
			if content.Text() != tt.input || content.Digest() != sha256.Sum256([]byte(tt.input)) {
				t.Fatal("source or digest changed")
			}
			if content.Len() != len(tt.raw) || len(content.Lines()) != len(tt.raw) {
				t.Fatalf("line count = %d, want %d", content.Len(), len(tt.raw))
			}
			offset := 0
			for i, line := range content.Lines() {
				if line.Number() != i+1 || line.Span().StartByte() != offset || line.Span().EndByte() != offset+len(tt.raw[i]) || line.Raw() != tt.raw[i] || line.Text() != tt.text[i] {
					t.Fatalf("line %d mismatched expected text or byte range", i+1)
				}
				if got, ok := content.Line(i + 1); !ok || got != line {
					t.Fatalf("indexed line = %#v, %v", got, ok)
				}
				offset += len(tt.raw[i])
			}
			for _, number := range []int{-1, 0, content.Len() + 1} {
				if line, ok := content.Line(number); ok || line != (parser.Line{}) {
					t.Fatalf("Line(%d) = %#v, %v", number, line, ok)
				}
			}
		})
	}
}

func TestNewLongLine(t *testing.T) {
	t.Parallel()
	text := strings.Repeat("x", 128<<10)
	content := newContent(t, text+"\r\nlast")
	line, ok := content.Line(1)
	if !ok || line.Text() != text || line.Span().EndByte() != len(text)+2 || content.Len() != 2 {
		t.Fatal("long physical line was truncated or split")
	}
}

func TestInputLimits(t *testing.T) {
	constructors := []struct {
		name string
		new  func(string, parser.Limits) (parser.Content, error)
	}{
		{name: "string", new: func(text string, limits parser.Limits) (parser.Content, error) {
			return parser.New(t.Context(), text, limits)
		}},
		{name: "reader", new: func(text string, limits parser.Limits) (parser.Content, error) {
			return parser.Read(t.Context(), strings.NewReader(text), limits)
		}},
	}
	tests := []struct {
		name   string
		input  string
		limits parser.Limits
		err    error
	}{
		{name: "exact bytes", input: "ab", limits: parser.Limits{MaxBytes: 2}},
		{name: "excess bytes", input: "abc", limits: parser.Limits{MaxBytes: 2}, err: parser.ErrLimit},
		{name: "byte units", input: "中", limits: parser.Limits{MaxBytes: 2}, err: parser.ErrLimit},
		{name: "exact terminated lines", input: "a\nb\n", limits: parser.Limits{MaxLines: 2}},
		{name: "exact unterminated lines", input: "a\nb", limits: parser.Limits{MaxLines: 2}},
		{name: "excess terminated lines", input: "a\nb\n", limits: parser.Limits{MaxLines: 1}, err: parser.ErrLimit},
		{name: "excess unterminated lines", input: "a\nb", limits: parser.Limits{MaxLines: 1}, err: parser.ErrLimit},
		{name: "empty lines count", input: "\n\n", limits: parser.Limits{MaxLines: 1}, err: parser.ErrLimit},
		{name: "negative bytes", limits: parser.Limits{MaxBytes: -1}, err: parser.ErrInvalidLimits},
		{name: "negative lines", limits: parser.Limits{MaxLines: -1}, err: parser.ErrInvalidLimits},
		{name: "maximum integer", input: "x", limits: parser.Limits{MaxBytes: int(^uint(0) >> 1)}},
	}
	for _, constructor := range constructors {
		t.Run(constructor.name, func(t *testing.T) {
			for _, tt := range tests {
				t.Run(tt.name, func(t *testing.T) {
					t.Parallel()
					content, err := constructor.new(tt.input, tt.limits)
					if !errors.Is(err, tt.err) {
						t.Fatalf("error = %v, want %v", err, tt.err)
					}
					if tt.err != nil {
						if content != (parser.Content{}) {
							t.Fatal("failed construction exposed partial content")
						}
						return
					}
					if content == (parser.Content{}) || content.Text() != tt.input {
						t.Fatal("accepted input changed")
					}
				})
			}
		})
	}
}

func TestDefaultLimits(t *testing.T) {
	tests := []struct {
		name  string
		input string
	}{
		{name: "bytes", input: strings.Repeat("x", parser.DefaultMaxBytes+1)},
		{name: "lines", input: strings.Repeat("\n", parser.DefaultMaxLines+1)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if content, err := parser.New(t.Context(), tt.input, parser.Limits{}); content != (parser.Content{}) || !errors.Is(err, parser.ErrLimit) {
				t.Fatalf("default limit: content present = %v, error = %v", content != (parser.Content{}), err)
			}
			content, err := parser.Read(t.Context(), strings.NewReader(tt.input), parser.Limits{})
			if content != (parser.Content{}) || !errors.Is(err, parser.ErrLimit) {
				t.Fatalf("default reader limit: content present = %v, error = %v", content != (parser.Content{}), err)
			}
		})
	}
}

func TestContentZeroValueAndIsolation(t *testing.T) {
	var empty parser.Content
	if empty.Text() != "" || empty.Len() != 0 || empty.Digest() != sha256.Sum256(nil) {
		t.Fatal("zero Content is not empty")
	}
	if line, ok := empty.Cursor().Next(); ok || line != (parser.Line{}) {
		t.Fatal("empty Content returned a line")
	}
	content := newContent(t, "first\r\nsecond\n")
	lines := content.Lines()
	lines[0] = parser.Line{}
	line, _ := content.Line(1)
	if line.Raw() != "first\r\n" || line.Number() != 1 {
		t.Fatal("returned slice changed the content")
	}
	digest := content.Digest()
	digest[0] ^= 1
	if content.Digest() == digest {
		t.Fatal("returned digest changed the content")
	}
}

func TestContentLineAtAndAll(t *testing.T) {
	content := newContent(t, "中\r\n\nx\rz")
	for offset, number := range []int{1, 1, 1, 1, 1, 2, 3, 3, 4} {
		line, ok := content.LineAt(offset)
		if !ok || line.Number() != number {
			t.Fatalf("LineAt(%d) = %#v, %v", offset, line, ok)
		}
	}
	for _, offset := range []int{-1, 9, 10} {
		if line, ok := content.LineAt(offset); ok || line != (parser.Line{}) {
			t.Fatalf("invalid offset accepted: %d", offset)
		}
	}
	all := content.All()
	for range 2 {
		if !slices.Equal(slices.Collect(all), content.Lines()) {
			t.Fatal("iterator is not a repeatable source-order traversal")
		}
		count := 0
		for range all {
			count++
			break
		}
		if count != 1 {
			t.Fatal("early stop was ignored")
		}
	}
	var empty parser.Content
	if _, ok := empty.LineAt(0); ok || len(slices.Collect(empty.All())) != 0 {
		t.Fatal("empty content produced a line")
	}
}

func TestContentSpan(t *testing.T) {
	const source = "one\r\ntwo\rthree\nfour"
	content := newContent(t, source)
	lines := content.Lines()
	for first := 1; first <= content.Len(); first++ {
		for last := first; last <= content.Len(); last++ {
			var want strings.Builder
			for _, line := range lines[first-1 : last] {
				want.WriteString(line.Raw())
			}
			got, ok := content.Span(first, last)
			if !ok || got != want.String() {
				t.Fatalf("Span(%d, %d) = %q, %v; want %q", first, last, got, ok, want.String())
			}
		}
	}
	for _, interval := range [][2]int{{0, 1}, {2, 1}, {1, 5}, {5, 5}} {
		if got, ok := content.Span(interval[0], interval[1]); ok || got != "" {
			t.Fatalf("Span(%d, %d) accepted an invalid interval", interval[0], interval[1])
		}
	}
	var empty parser.Content
	if _, ok := empty.Span(1, 1); ok {
		t.Fatal("empty Content returned a span")
	}
}

func TestContentRedactsFormatting(t *testing.T) {
	const secret = "enable secret hunter2"
	content := newContent(t, "hostname edge\n"+secret+"\n")
	wrapped := struct{ Config parser.Content }{content}
	var out strings.Builder
	fmt.Fprintf(&out, "%v %+v %s %q %#v %v", content, content, content, content, content, wrapped)
	text := slog.New(slog.NewTextHandler(&out, nil))
	text.Info("loaded", "content", content)
	json := slog.New(slog.NewJSONHandler(&out, nil))
	json.Info("loaded", "content", content)
	if strings.Contains(out.String(), "hunter2") {
		t.Fatalf("formatting disclosed the source: %s", out.String())
	}
	digest := content.Digest()
	for _, want := range []string{"lines: 2", fmt.Sprintf("%x", digest[:]), "content.lines=2", `"bytes":36`} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("summary lacks %q: %s", want, out.String())
		}
	}
}

func sameLine(a, b parser.Line) bool {
	return a.Number() == b.Number() && a.Raw() == b.Raw() && a.Text() == b.Text() && a.Span().StartByte() == b.Span().StartByte() && a.Span().EndByte() == b.Span().EndByte()
}
