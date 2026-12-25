package parser_test

import (
	"slices"
	"testing"

	"github.com/gatework/parser"
)

func FuzzView(f *testing.F) {
	f.Add("a\rX\n\x00\xffz", []byte{0, 0, 1, 0, 1, 1, 0}, uint16(0), uint16(4))
	f.Add("", []byte{}, uint16(0), uint16(0))
	f.Fuzz(func(t *testing.T, raw string, mask []byte, a, b uint16) {
		if len(raw) > 4096 {
			t.Skip()
		}
		c := newContent(t, raw)
		var cuts []parser.Exclusion
		var visible []byte
		var origin []int
		for i := range len(raw) {
			if len(mask) > 0 && mask[i%len(mask)]&1 != 0 {
				cuts = append(cuts, cut(c, i, i+1))
				continue
			}
			visible = append(visible, raw[i])
			origin = append(origin, i)
		}
		v, err := c.Exclude(t.Context(), cuts, parser.Options{})
		if err != nil || v.Text() != string(visible) {
			t.Fatalf("projection error %v", err)
		}
		lines := slices.Collect(v.All())
		ref := newContent(t, string(visible))
		if len(lines) != ref.Len() {
			t.Fatal("line count")
		}
		for i, line := range lines {
			want, _ := ref.Line(i + 1)
			if line.Text() != want.Text() || line.StartByte() != want.Span().StartByte() {
				t.Fatal("line body mismatch")
			}
		}
		x, y := int(a)%(v.Len()+1), int(b)%(v.Len()+1)
		start, end := min(x, y), max(x, y)
		part, ok := v.Fragment(start, end)
		if !ok || part.Text() != string(visible[start:end]) {
			t.Fatal("fragment mismatch")
		}
		var got []int
		for s := range part.Spans() {
			if s.StartByte() >= s.EndByte() || s.Content() != c {
				t.Fatal("bad span")
			}
			for j := s.StartByte(); j < s.EndByte(); j++ {
				got = append(got, j)
			}
		}
		if !slices.Equal(got, origin[start:end]) {
			t.Fatal("bad byte mapping")
		}
	})
}
