package parser_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/gatework/parser"
)

func TestCoverage_Remaining(t *testing.T) {
	t.Parallel()
	c := newContent(t, strings.Repeat("c", 132))
	v := c.View()
	cover := v.Coverage()
	line := c.Cursor()
	part := func(a, b int) parser.Fragment { f, _ := v.Fragment(a, b); return f }
	for _, f := range []parser.Fragment{part(63, 65), part(63, 65), part(64, 128), part(131, 132), part(132, 132)} {
		if err := cover.Mark(f); err != nil {
			t.Fatal(err)
		}
	}
	if err := cover.Unmark(part(64, 66)); err != nil {
		t.Fatal(err)
	}
	want := []parser.Fragment{part(0, 63), part(64, 66), part(128, 131)}
	if got := slices.Collect(cover.Remaining()); !slices.Equal(got, want) || cover.RemainingBytes() != 68 {
		t.Fatalf("remaining = %v", got)
	}
	other, err := c.Exclude(t.Context(), []parser.Exclusion{cut(c, 0, 1)}, parser.Options{})
	if err != nil {
		t.Fatal(err)
	}
	foreign, _ := other.Fragment(0, 1)
	if _, err := cover.IsMarked(foreign); !errors.Is(err, parser.ErrSourceRange) {
		t.Fatal("accepted a foreign query")
	}
	for _, tc := range []struct {
		f    parser.Fragment
		want bool
	}{{part(63, 64), true}, {part(64, 64), true}, {part(63, 65), false}, {part(66, 128), true}} {
		if got, err := cover.IsMarked(tc.f); err != nil || got != tc.want {
			t.Fatalf("IsMarked(%v) = %v, %v", tc.f, got, err)
		}
	}
	if !errors.Is(cover.Mark(foreign), parser.ErrSourceRange) || cover.RemainingBytes() != 68 {
		t.Fatal("foreign view")
	}
	for range cover.Remaining() {
		break
	}
	n := 0
	for f := range cover.Remaining() {
		if n == 0 {
			if err := cover.Mark(want[1]); err != nil {
				t.Fatal(err)
			}
		}
		if err := cover.Mark(f); err != nil {
			t.Fatal(err)
		}
		n++
	}
	if n != 2 || cover.RemainingBytes() != 0 || line.UnparsedCount() != 1 || line.UnparsedText() != c.Text() {
		t.Fatal("coverage is not live or changed line marks")
	}
	var zero parser.Coverage
	if err := zero.Mark(parser.Fragment{}); err != nil || zero.RemainingBytes() != 0 || len(slices.Collect(zero.Remaining())) != 0 {
		t.Fatal("zero coverage")
	}
}

func FuzzCoverage(f *testing.F) {
	f.Add(uint8(132), []byte{63, 65, 1, 63, 128, 0, 64, 129, 1})
	f.Add(uint8(0), []byte{})
	f.Fuzz(func(t *testing.T, size uint8, ops []byte) {
		n := int(size)
		v := newContent(t, strings.Repeat("x", n)).View()
		cover := v.Coverage()
		marks := make([]bool, n)
		for i := 0; i+2 < len(ops) && i < 768; i += 3 {
			a, b := int(ops[i])%(n+1), int(ops[i+1])%(n+1)
			lo, hi := min(a, b), max(a, b)
			mark := ops[i+2]%2 == 1
			fragment, _ := v.Fragment(lo, hi)
			set := cover.Unmark
			if mark {
				set = cover.Mark
			}
			if err := set(fragment); err != nil {
				t.Fatal(err)
			}
			for j := lo; j < hi; j++ {
				marks[j] = mark
			}
			if got, err := cover.IsMarked(fragment); err != nil || got != (mark || lo == hi) {
				t.Fatal("query after update")
			}
		}
		var want []parser.Fragment
		count := 0
		for i := 0; i < n; {
			if marks[i] {
				i++
				continue
			}
			start := i
			for i < n && !marks[i] {
				i++
			}
			count += i - start
			part, _ := v.Fragment(start, i)
			want = append(want, part)
		}
		if got := slices.Collect(cover.Remaining()); !slices.Equal(got, want) || cover.RemainingBytes() != count {
			t.Fatalf("got %v, want %v", got, want)
		}
	})
}
