package table_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/gatework/parser"
	"github.com/gatework/parser/table"
)

func FuzzTable(f *testing.F) {
	for mode, seed := range []string{
		"ID Name\r\nx  one\nID   Name\n     two\ny    three",
		"--- ---\na   b\n-- -- --\nc  d  e",
		"x\ty  z\n  extra\n\xff\x00\n",
		"abc123\n\rxx\n",
		"中文\ne\u0301x\xff\n",
		"ID Name\n-- ---\nx  item\nID Name\n",
	} {
		f.Add(seed, byte(mode))
	}
	f.Fuzz(func(t *testing.T, source string, mode byte) {
		if len(source) > 8192 {
			t.Skip()
		}
		v := view(t, source)
		s := table.Schema{Continuation: func(l parser.Fragment) (int, bool) {
			return 1, strings.HasPrefix(l.Text(), "  ")
		}}
		switch mode % 6 {
		case 0:
			s.Headers = [][]string{{"ID", "Name"}, {"Slot", "ID", "Name"}}
		case 1:
			s.Ruler = '-'
		case 2:
			s.Fields = 2
		case 3:
			s.Starts = []int{0, 3}
		case 4:
			s.Starts = []int{0, 2}
			s.Width = func(r rune) int {
				if r > 127 {
					return 2
				}
				return 1
			}
		case 5:
			s.Headers, s.Ruler = [][]string{{"ID", "Name"}}, '-'
		}
		tables, report, err := table.Parse(t.Context(), v, s)
		if err != nil {
			if !errors.Is(err, parser.ErrLimit) || tables != nil || !report.Complete() {
				t.Fatal("unexpected fatal result")
			}
			return
		}
		if !report.Complete() {
			s.Options.Strict = true
			strict, issues, err := table.Parse(t.Context(), v, s)
			if strict != nil || !errors.Is(err, parser.ErrIncomplete) || !slices.Equal(report.Diagnostics(), issues.Diagnostics()) {
				t.Fatal("inconsistent strict recovery")
			}
		}
		end := 0
		for _, block := range tables {
			for row := range block.Rows() {
				for line := range row.Lines() {
					if line.View() != v || line.StartByte() < end {
						t.Fatal("misordered or detached row")
					}
					end = line.EndByte()
				}
				count := 0
				for c := range row.Cells() {
					count++
					checkCell(t, v, c)
				}
				if count == 0 || count != row.Columns().Len() || count != block.Columns().Len() {
					t.Fatal("inconsistent column count")
				}
			}
		}
	})
}

func checkCell(t *testing.T, view parser.View, cell table.Cell) {
	t.Helper()
	end := 0
	var parts []string
	for part := range cell.Parts() {
		if part.View() != view || part.StartByte() < end {
			t.Fatal("misordered or detached cell")
		}
		end = part.EndByte()
		var b strings.Builder
		for span := range part.Spans() {
			b.WriteString(span.Text())
		}
		if b.String() != part.Text() {
			t.Fatal("incorrect source mapping")
		}
		if part.Text() != "" {
			parts = append(parts, part.Text())
		}
	}
	if strings.Join(parts, " ") != cell.Text() {
		t.Fatal("cell lost source text")
	}
}
