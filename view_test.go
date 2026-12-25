package parser_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/gatework/parser"
)

func cut(c parser.Content, start, end int) parser.Exclusion {
	s, _ := c.Bytes(start, end)
	return parser.Exclusion{Span: s, Reason: "test"}
}

func TestView_Source(t *testing.T) {
	t.Parallel()
	c := newContent(t, "x\r\n01abXXcd!z\r\n\n\xff.")
	cuts := []parser.Exclusion{cut(c, 0, 3), cut(c, 3, 5), cut(c, 7, 8), cut(c, 8, 9), cut(c, 11, 12), cut(c, 17, 18)}
	v, err := c.Exclude(t.Context(), cuts, parser.Options{})
	if err != nil || v.Content() != c || v.Text() != "abcdz\r\n\n\xff" {
		t.Fatalf("projection %q: %v", v.Text(), err)
	}
	original := slices.Clone(cuts)
	cuts[0] = parser.Exclusion{}
	snapshot := v.Exclusions()
	snapshot[1] = parser.Exclusion{}
	if !slices.Equal(v.Exclusions(), original) {
		t.Fatal("exclusions aliased caller storage")
	}
	lines := slices.Collect(v.All())
	if len(lines) != 3 || lines[1].Text() != "" || lines[1].LineNumber() != 3 || lines[2].Text() != "\xff" {
		t.Fatalf("lines = %v", lines)
	}
	f, ok := lines[0].Slice(1, 5)
	if !ok || f.View() != v || f.StartByte() != 1 || f.EndByte() != 5 || f.LineNumber() != 2 || f.Text() != "bcdz" {
		t.Fatalf("fragment = %v", f)
	}
	got := slices.Collect(f.Spans())
	want := []parser.Span{cut(c, 6, 7).Span, cut(c, 9, 11).Span, cut(c, 12, 13).Span}
	if !slices.Equal(got, want) || got[0].LineNumber() != 2 || got[0].Content() != c {
		t.Fatalf("spans = %v", got)
	}
	for range f.Spans() {
		break
	}
	for range v.All() {
		break
	}
	for range c.View().All() {
		break
	}
	if s, ok := c.Bytes(len(c.Text()), len(c.Text())); !ok || s.LineNumber() != 0 {
		t.Fatal("raw EOF has a line")
	}
	for _, view := range []parser.View{v, c.View(), {}} {
		eof, ok := view.Fragment(view.Len(), view.Len())
		if !ok || eof.LineNumber() != 0 || eof.Text() != "" || len(slices.Collect(eof.Spans())) != 0 {
			t.Fatal("invalid EOF fragment")
		}
	}
}

func TestView_Bounds(t *testing.T) {
	t.Parallel()
	c := newContent(t, "onetwo")
	v, err := c.Exclude(t.Context(), nil, parser.Options{})
	if err != nil || v != c.View() || v.Exclusions() != nil {
		t.Fatal("identity view")
	}
	f, _ := v.Fragment(0, v.Len())
	for _, bounds := range [][2]int{{-1, 1}, {3, 2}, {0, 7}} {
		a, b := bounds[0], bounds[1]
		_, raw := c.Bytes(a, b)
		_, visible := v.Fragment(a, b)
		_, part := f.Slice(a, b)
		if raw || visible || part {
			t.Fatalf("accepted invalid bounds %v", bounds)
		}
	}
	for _, bad := range [][]parser.Exclusion{
		{cut(c, 1, 1)}, {cut(c, 1, 4), cut(c, 2, 6)}, {cut(c, 5, 6), cut(c, 0, 1)},
		{cut(newContent(t, c.Text()), 0, 1)}, {{}},
	} {
		if got, err := c.Exclude(t.Context(), bad, parser.Options{}); got != (parser.View{}) || !errors.Is(err, parser.ErrSourceRange) {
			t.Fatalf("invalid projection = %v, %v", got, err)
		}
	}
	all := []parser.Exclusion{cut(c, 0, 2), cut(c, 2, 6)}
	empty, err := c.Exclude(t.Context(), all, parser.Options{})
	if err != nil || empty.Content() != c || empty.Len() != 0 || len(slices.Collect(empty.All())) != 0 {
		t.Fatal("complete removal")
	}
	if _, err := c.Exclude(t.Context(), all, parser.Options{MaxItems: 1}); !errors.Is(err, parser.ErrLimit) {
		t.Fatal(err)
	}
	if _, err := c.Exclude(t.Context(), all, parser.Options{MaxItems: -1}); !errors.Is(err, parser.ErrInvalidLimits) {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := c.Exclude(ctx, nil, parser.Options{}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestCursor_SourceReassignment(t *testing.T) {
	t.Parallel()
	c := newContent(t, strings.Repeat("a\n", 65))
	cursor := c.Cursor()
	origin := cursor.Content()
	checkpoint := cursor.Checkpoint()
	c = newContent(t, "replaced")
	if cursor.Content() != origin || cursor.Content() == c || cursor.UnparsedCount() != 65 {
		t.Fatal("reassignment changed the cursor source")
	}
	if err := cursor.SetParsed(65, true); err != nil {
		t.Fatal(err)
	}
	if err := cursor.Seek(65); err != nil {
		t.Fatal(err)
	}
	if err := cursor.Restore(checkpoint); err != nil || cursor.Position() != 0 || cursor.UnparsedCount() != 64 {
		t.Fatal("restore changed flags")
	}
	if err := origin.Cursor().Restore(checkpoint); !errors.Is(err, parser.ErrCheckpoint) {
		t.Fatal(err)
	}
}
