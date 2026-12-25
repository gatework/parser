package parser_test

import (
	"strings"
	"testing"

	"github.com/gatework/parser"
)

func BenchmarkView(b *testing.B) {
	const row = "up |link\r\n"
	const count = 4096
	c, err := parser.New(b.Context(), strings.Repeat(row, count), parser.Limits{})
	if err != nil {
		b.Fatal(err)
	}
	cuts := make([]parser.Exclusion, count)
	for i := range cuts {
		start := i*len(row) + 3
		cuts[i] = cut(c, start, start+1)
	}
	b.Run("exclude", func(b *testing.B) {
		b.SetBytes(int64(len(c.Text())))
		b.ReportAllocs()
		for b.Loop() {
			v, err := c.Exclude(b.Context(), cuts, parser.Options{})
			if err != nil || v.Len() != count*(len(row)-1) {
				b.Fatal(err)
			}
		}
	})
	v, err := c.Exclude(b.Context(), cuts, parser.Options{})
	if err != nil {
		b.Fatal(err)
	}
	b.Run("spans", func(b *testing.B) {
		f, _ := v.Fragment(0, v.Len())
		b.ReportAllocs()
		for b.Loop() {
			n := 0
			for s := range f.Spans() {
				n += len(s.Text())
			}
			if n != v.Len() {
				b.Fatal("bad mapping")
			}
		}
	})
	b.Run("coverage", func(b *testing.B) {
		cv := v.Coverage()
		b.ReportAllocs()
		for b.Loop() {
			for f := range v.All() {
				if err := cv.Mark(f); err != nil {
					b.Fatal(err)
				}
			}
			n := 0
			for f := range cv.Remaining() {
				n += len(f.Text())
			}
			if n != 2*count {
				b.Fatal("bad coverage")
			}
			full, _ := v.Fragment(0, v.Len())
			if err := cv.Unmark(full); err != nil {
				b.Fatal(err)
			}
		}
	})
}
