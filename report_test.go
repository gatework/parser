package parser_test

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/gatework/parser"
)

func TestReport_Diagnostics(t *testing.T) {
	t.Parallel()
	var r parser.Report
	v := newContent(t, "a\r\nb").View()
	at, _ := v.Fragment(3, 4)
	o := parser.Options{MaxDiagnostics: 1}
	if !r.Complete() || r.Err(parser.Options{Strict: true}) != nil {
		t.Fatal("zero report")
	}
	if err := r.Add(o, "example", at); err != nil {
		t.Fatal(err)
	}
	if r.Complete() || r.Err(o) != nil || !errors.Is(r.Err(parser.Options{Strict: true}), parser.ErrIncomplete) {
		t.Fatal("bad strictness")
	}
	got := r.Diagnostics()
	if len(got) != 1 || got[0].Line != 2 || got[0].At != at {
		t.Fatalf("unexpected diagnostics %v", got)
	}
	got[0].Code = "changed"
	if r.Diagnostics()[0].Code != "example" {
		t.Fatal("diagnostics alias")
	}
	var limit *parser.LimitError
	if err := r.Add(o, "extra", at); !errors.As(err, &limit) || limit.Resource != parser.ResourceDiagnostics || limit.Observed != 2 || !errors.Is(err, parser.ErrLimit) {
		t.Fatal(err)
	}
	if err := r.Add(parser.Options{MaxDiagnostics: -1}, "example", at); !errors.Is(err, parser.ErrInvalidLimits) {
		t.Fatal(err)
	}
	if !errors.Is(o.CheckItems(-1), parser.ErrInvalidLimits) || !errors.Is(o.CheckItems(parser.DefaultMaxItems+1), parser.ErrLimit) {
		t.Fatal("item limits")
	}
	for _, r := range []parser.Resource{parser.ResourceBytes, parser.ResourceLines, parser.ResourceDepth, parser.ResourceDiagnostics, parser.ResourceItems} {
		if !r.Valid() || r.String() != string(r) {
			t.Fatal("resource identifier")
		}
	}
	if parser.Resource("").Valid() {
		t.Fatal("zero resource")
	}
}

type inputError string

func (e inputError) Error() string { return string(e) }

func TestReaderErrors(t *testing.T) {
	t.Parallel()
	const failure = inputError("untrusted_reader_123")
	_, err := parser.Read(t.Context(), iotest.ErrReader(failure), parser.Limits{})
	var typed inputError
	if !errors.As(err, &typed) || typed != failure || !errors.Is(err, failure) {
		t.Fatal("lost reader cause")
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	bad := readFunc(func(p []byte) (int, error) { cancel(); return len(p) + 1, failure })
	c, joined := parser.Read(ctx, bad, parser.Limits{})
	if c != (parser.Content{}) || !errors.Is(joined, parser.ErrInvalidReader) || !errors.Is(joined, context.Canceled) || !errors.Is(joined, failure) {
		t.Fatal("lost invalid read or concurrent cause")
	}
	for _, e := range []error{err, joined} {
		checkRedaction(t, string(failure), e)
		checkRedaction(t, string(failure), struct{ private error }{e})
	}
}

func TestRead_Boundaries(t *testing.T) {
	t.Parallel()
	for _, n := range []int{4096, 32 << 10, 1 << 20, 4 << 20} {
		input := strings.Repeat("x", n-1) + "\r\n\xff\rz\n"
		c, err := parser.Read(t.Context(), iotest.DataErrReader(strings.NewReader(input)), parser.Limits{MaxBytes: len(input), MaxLines: 3})
		if err != nil || c.Len() != 3 || c.Text() != input || c.Digest() != sha256.Sum256([]byte(input)) {
			t.Fatalf("boundary %d: %v", n, err)
		}
		if _, err := parser.Read(t.Context(), io.LimitReader(strings.NewReader(input), int64(len(input))), parser.Limits{MaxBytes: n}); !errors.Is(err, parser.ErrLimit) {
			t.Fatal(err)
		}
	}
}

func TestRedaction(t *testing.T) {
	t.Parallel()
	const secret = "CREDENTIAL_8932"
	c := newContent(t, secret+"\r\n")
	l, _ := c.Line(1)
	v, err := c.Exclude(t.Context(), []parser.Exclusion{cut(c, len(secret), len(secret)+1)}, parser.Options{})
	if err != nil {
		t.Fatal(err)
	}
	f, _ := v.Fragment(0, v.Len())
	var r parser.Report
	if err := r.Add(parser.Options{}, "example", f); err != nil {
		t.Fatal(err)
	}
	for _, value := range []any{c, &c, l, &l, l.Span(), v, &v, f, &f, r, &r, r.Diagnostics(), v.Exclusions(), v.Coverage(), c.Cursor(),
		struct {
			hidden  parser.Content
			private parser.Fragment
			Line    parser.Line
		}{c, f, l}, []parser.Content{c}} {
		checkRedaction(t, secret, value)
	}
}

func checkRedaction(t *testing.T, secret string, value any) {
	t.Helper()
	var out strings.Builder
	for _, format := range []string{"%v", "%+v", "%#v", "%q", "%s", "%x", "%d"} {
		fmt.Fprintf(&out, format, value)
	}
	slog.New(slog.NewJSONHandler(&out, nil)).Info("check", "data", value)
	slog.New(slog.NewTextHandler(&out, nil)).Info("check", "data", value)
	if strings.Contains(out.String(), secret) || strings.Contains(out.String(), fmt.Sprintf("%x", secret)) {
		t.Fatalf("formatting exposed data via %T", value)
	}
}
