package table_test

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"log/slog"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/gatework/parser"
	"github.com/gatework/parser/table"
)

func view(tb testing.TB, input string) parser.View {
	tb.Helper()
	content, err := parser.New(tb.Context(), input, parser.Limits{})
	if err != nil {
		tb.Fatal(err)
	}
	return content.View()
}

func parse(t *testing.T, input string, schema table.Schema) []table.Table {
	t.Helper()
	tables, report, err := table.Parse(t.Context(), view(t, input), schema)
	if err != nil || !report.Complete() {
		t.Fatalf("unexpected table failure: %v, issues=%v", err, report.Diagnostics())
	}
	return tables
}

func values(r table.Row) []string {
	var out []string
	for c := range r.Cells() {
		out = append(out, c.Text())
	}
	return out
}

func numbers(seq iter.Seq[parser.Fragment]) []int {
	var out []int
	for part := range seq {
		out = append(out, part.LineNumber())
	}
	return out
}

func continued(line parser.Fragment) (int, bool) {
	return 2, strings.HasPrefix(line.Text(), "  ")
}

func TestParse_pages(t *testing.T) {
	t.Parallel()
	const input = "details for Port State Description\r\n" +
		"Port    State   Description\n" +
		"E1      up      one  two\r\n" +
		"<page>\r" +
		"Port  State  Description\n" +
		"             three  \n" +
		"             four\n" +
		"E2    down   five\n" +
		"Slot  Type\n" +
		"S1    module\n" +
		"\n" +
		"Slot    Type\n" +
		"S2      fan"
	schema := table.Schema{
		Headers:      [][]string{{"Port", "State", "Description"}, {"Slot", "Type"}},
		Skip:         func(l parser.Fragment) bool { return l.Text() == "<page>" },
		Continuation: continued,
	}
	tables := parse(t, input, schema)
	if len(tables) != 3 || tables[0].Len() != 2 || tables[1].Len() != 1 || tables[2].Len() != 1 {
		t.Fatalf("wrong segments: %v", tables)
	}
	if tables[0].Variant() != 0 || tables[1].Variant() != 1 || tables[2].Variant() != 1 ||
		!slices.Equal(numbers(tables[0].Headers()), []int{2, 5}) {
		t.Fatal("header metadata lost")
	}
	if got, ok := tables[0].Columns().Start(2); !ok || got != 16 {
		t.Fatalf("initial description column = %d", got)
	}
	rows := slices.Collect(tables[0].Rows())
	if !slices.Equal(values(rows[0]), []string{"E1", "up", "one  two three four"}) ||
		!slices.Equal(values(rows[1]), []string{"E2", "down", "five"}) {
		t.Fatal("row contents changed")
	}
	if got, ok := rows[1].Columns().Start(2); !ok || got != 13 {
		t.Fatalf("second page column = %d", got)
	}
	cell, ok := rows[0].Cell(2)
	if !ok || !slices.Equal(numbers(cell.Parts()), []int{3, 6, 7}) ||
		!slices.Equal(numbers(rows[0].Lines()), []int{3, 6, 7}) {
		t.Fatal("source lines lost")
	}
	lines := slices.Collect(rows[0].Lines())
	if lines[1].Text() != "             three  " {
		t.Fatal("continuation indentation lost")
	}
	for _, n := range []int{-1, 3, math.MaxInt} {
		if _, ok := rows[1].Cell(n); ok {
			t.Fatal("invalid cell accepted")
		}
		if _, ok := rows[1].Columns().Start(n); ok {
			t.Fatal("invalid column accepted")
		}
	}
}

func TestParse_layouts(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		input  string
		schema table.Schema
		want   []string
	}{
		{"explicit packed", "ab01rest value", table.Schema{Starts: []int{0, 2, 4}}, []string{"ab", "01", "rest value"}},
		{"explicit override", "Index State\n01up", table.Schema{Headers: [][]string{{"Index", "State"}}, Starts: []int{0, 2}}, []string{"01", "up"}},
		{"byte oriented", "\xff   \xfe\x00", table.Schema{Starts: []int{0, 4}}, []string{"\xff", "\xfe\x00"}},
		{"empty fields", "A   B   C\n1        ", table.Schema{Headers: [][]string{{"A", "B", "C"}}}, []string{"1", "", ""}},
		{"multiword labels", "  Local Port   Remote ID\n  E1           E2", table.Schema{Headers: [][]string{{"Local Port", "Remote ID"}}}, []string{"E1", "E2"}},
		{"ruler only", "header\n---- -- ----\na    b  cd  ef", table.Schema{Ruler: '-'}, []string{"a", "b", "cd  ef"}},
		{"ruler with header", "Port Description\n----   ----\nE1     hello", table.Schema{Headers: [][]string{{"Port", "Description"}}, Ruler: '-'}, []string{"E1", "hello"}},
		{"whitespace", "\tE1 \t  down\t core  link\t ", table.Schema{Fields: 3}, []string{"E1", "down", "core  link"}},
		{"whitespace with header", "Port State Description\nE1   down core  link", table.Schema{Headers: [][]string{{"Port", "State", "Description"}}, Fields: 3}, []string{"E1", "down", "core  link"}},
		{"single field", "  alpha  beta \t", table.Schema{Fields: 1}, []string{"alpha  beta"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			tables := parse(t, tt.input, tt.schema)
			if len(tables) != 1 || tables[0].Len() != 1 || tables[0].Columns().Len() != len(tt.want) {
				t.Fatal("missing table, row or column")
			}
			row := slices.Collect(tables[0].Rows())[0]
			if got := values(row); !slices.Equal(got, tt.want) {
				t.Fatal("wrong cell values")
			}
			for i, want := range tt.want {
				c, ok := row.Cell(i)
				parts := slices.Collect(c.Parts())
				if !ok || len(parts) != 1 || parts[0].Text() != want {
					t.Fatal("actual cell missing source")
				}
			}
			if tt.schema.Fields != 0 {
				if _, ok := row.Columns().Start(0); ok {
					t.Fatal("whitespace has no fixed position")
				}
			}
			if tt.schema.Ruler != 0 && len(numbers(tables[0].Rulers())) != 1 {
				t.Fatal("missing ruler")
			}
			if len(tt.schema.Headers) == 0 && tables[0].Variant() != -1 {
				t.Fatal("unexpected variant")
			}
		})
	}
}

func TestParse_display(t *testing.T) {
	t.Parallel()
	width := func(r rune) int {
		switch {
		case r == '\u0301':
			return 0
		case r > 127:
			return 2
		default:
			return 1
		}
	}
	s := table.Schema{Headers: [][]string{{"端口", "状态"}}, Width: width}
	tables := parse(t, "端口   状态\nE1     正常\n接口   正常", s)
	rows := slices.Collect(tables[0].Rows())
	if len(rows) != 2 || !slices.Equal(values(rows[0]), []string{"E1", "正常"}) ||
		!slices.Equal(values(rows[1]), []string{"接口", "正常"}) {
		t.Fatal("incorrect wide cells")
	}
	if n, _ := rows[0].Columns().Start(1); n != 7 {
		t.Fatalf("wrong column position %d", n)
	}
	tables = parse(t, "e\u0301x", table.Schema{Starts: []int{0, 1}, Width: width})
	r := slices.Collect(tables[0].Rows())[0]
	if !slices.Equal(values(r), []string{"e\u0301", "x"}) {
		t.Fatal("detached combining mark")
	}
}

func TestParse_unreliable(t *testing.T) {
	t.Parallel()
	const input = "Port State Description\n" +
		"  orphan\n" +
		"E1   up    good\n" +
		"x\n" +
		"  not-good\n" +
		"longword   bad\n" +
		"Port Different\n" +
		"E3   up    ignored\n" +
		"Port State Description\n" +
		"E4   up    ok"
	schema := table.Schema{Headers: [][]string{{"Port", "State", "Description"}}, Continuation: continued}
	v := view(t, input)
	for _, strict := range []bool{false, true} {
		schema.Options.Strict = strict
		tables, report, err := table.Parse(t.Context(), v, schema)
		if strict {
			if !errors.Is(err, parser.ErrIncomplete) || tables != nil {
				t.Fatal("strict mode published a partial result")
			}
		} else {
			if err != nil || len(tables) != 2 || tables[0].Len() != 1 || tables[1].Len() != 1 {
				t.Fatalf("unexpected recovery: %v err=%v", tables, err)
			}
			if got := values(slices.Collect(tables[0].Rows())[0])[2]; got != "good" {
				t.Fatal("an orphan continued the last valid row")
			}
		}
		ds := report.Diagnostics()
		want := []parser.Code{table.CodeContinuation, table.CodeShortRow, table.CodeContinuation, table.CodeMisaligned, table.CodeHeader}
		if report.Complete() || len(ds) != len(want) {
			t.Fatalf("wrong diagnostics %v", ds)
		}
		for i, n := range []int{2, 4, 5, 6, 7} {
			if ds[i].Line != n || ds[i].At.LineNumber() != n || ds[i].Code != want[i] {
				t.Fatalf("wrong diagnostic at %d: %v", i, ds[i])
			}
		}
	}
}

func TestParse_diagnostics(t *testing.T) {
	t.Parallel()
	labels := [][]string{{"ID", "Name"}}
	ruler := table.Schema{Headers: labels, Ruler: '-'}
	wide := table.Schema{Starts: []int{0, 1}, Width: func(rune) int { return 2 }}
	for _, tt := range []struct {
		name  string
		input string
		s     table.Schema
		code  parser.Code
		at    int
	}{
		{"missing header", "note ID Name", table.Schema{Headers: labels}, table.CodeHeader, 1},
		{"at EOF", "ID Name", ruler, table.CodeRuler, 1},
		{"before data", "ID Name\nE1 up", ruler, table.CodeRuler, 1},
		{"before heading", "ID Name\nID Name\n-- ---", ruler, table.CodeRuler, 1},
		{"extra column", "ID Name\n-- -- --", ruler, table.CodeRuler, 2},
		{"short whitespace", "  abc   ", table.Schema{Fields: 2}, table.CodeShortRow, 1},
		{"short display row", "x", table.Schema{Starts: []int{0, 4}, Width: wide.Width}, table.CodeShortRow, 1},
		{"split rune", "中", wide, table.CodeMisaligned, 1},
		{"bad encoding", "\xff", wide, table.CodeMisaligned, 1},
		{"negative width", "xy", table.Schema{Starts: []int{0, 1}, Width: func(rune) int { return -1 }}, table.CodeMisaligned, 1},
		{"overflow", "xy", table.Schema{Starts: []int{0}, Width: func(rune) int { return math.MaxInt }}, table.CodeMisaligned, 1},
		{"zero width heading", "ID Name", table.Schema{Headers: labels, Width: func(rune) int { return 0 }}, table.CodeMisaligned, 1},
		{"out of bounds continuation", "a b\n  extra", table.Schema{Fields: 2, Continuation: continued}, table.CodeContinuation, 2},
		{"prefix truncated", "xx  data", table.Schema{Starts: []int{2, 4}}, table.CodeMisaligned, 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, report, err := table.Parse(t.Context(), view(t, tt.input), tt.s)
			ds := report.Diagnostics()
			if err != nil || len(ds) != 1 || ds[0].Code != tt.code || ds[0].Line != tt.at {
				t.Fatalf("wrong recovery, diagnostics=%v error=%v", ds, err)
			}
		})
	}
}

func TestParse_invalid(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name string
		s    table.Schema
	}{
		{"no layout", table.Schema{}},
		{"multiple layouts", table.Schema{Ruler: '-', Starts: []int{0}}},
		{"negative fields", table.Schema{Fields: -1}},
		{"width with fields", table.Schema{Fields: 2, Width: func(rune) int { return 1 }}},
		{"space ruler", table.Schema{Ruler: ' '}},
		{"negative position", table.Schema{Starts: []int{-1}}},
		{"bad order", table.Schema{Starts: []int{1, 1}}},
		{"empty header", table.Schema{Headers: [][]string{{}}}},
		{"empty label", table.Schema{Headers: [][]string{{""}}}},
		{"padded label", table.Schema{Headers: [][]string{{" id"}}}},
		{"multiline label", table.Schema{Headers: [][]string{{"id\nslot"}}}},
		{"ambiguous labels", table.Schema{Headers: [][]string{{"id", "name"}, {"id name"}}}},
		{"layout mismatch", table.Schema{Headers: [][]string{{"id"}}, Fields: 2}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			tables, report, err := table.Parse(t.Context(), parser.View{}, tt.s)
			if tables != nil || !report.Complete() || !errors.Is(err, parser.ErrInvalidRules) {
				t.Fatalf("invalid schema accepted: %v", err)
			}
		})
	}
}

func TestParse_limits(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name string
		text string
		s    table.Schema
		want error
	}{
		{"bad limit", "", table.Schema{Fields: 1, Options: parser.Options{MaxItems: -1}}, parser.ErrInvalidLimits},
		{"too many columns", "", table.Schema{Fields: math.MaxInt}, parser.ErrLimit},
		{"excess cells", "aa bb\nxx yy", table.Schema{Fields: 2, Options: parser.Options{MaxItems: 4}}, parser.ErrLimit},
		{"excess rulers", "- - -", table.Schema{Ruler: '-', Options: parser.Options{MaxItems: 2}}, parser.ErrLimit},
		{"excess headers", "", table.Schema{Headers: [][]string{{"A", "B"}, {"C", "D"}}, Options: parser.Options{MaxItems: 3}}, parser.ErrLimit},
		{"excess continuations", "a b c\n  x", table.Schema{Fields: 3, Continuation: continued, Options: parser.Options{MaxItems: 6}}, parser.ErrLimit},
		{"excess faults", "x\ny", table.Schema{Fields: 3, Options: parser.Options{MaxDiagnostics: 1}}, parser.ErrLimit},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			tables, report, err := table.Parse(t.Context(), view(t, tt.text), tt.s)
			if tables != nil || !report.Complete() || !errors.Is(err, tt.want) {
				t.Fatalf("budget not enforced: %v", err)
			}
		})
	}
}

func TestParse_cancel(t *testing.T) {
	t.Parallel()
	v := view(t, "a b")
	ctx, cancel := context.WithCancel(t.Context())
	s := table.Schema{Fields: 2, Skip: func(parser.Fragment) bool { cancel(); return false }}
	for range 2 {
		tables, report, err := table.Parse(ctx, v, s)
		if tables != nil || !report.Complete() || !errors.Is(err, context.Canceled) {
			t.Fatal("published canceled input")
		}
	}
}

func TestParse_origin(t *testing.T) {
	t.Parallel()
	const source = "header\n01 sync<skip>hronized\n02 "
	c := view(t, source).Content()
	i := strings.Index(source, "<skip>")
	gap, _ := c.Bytes(i, i+len("<skip>"))
	v, err := c.Exclude(t.Context(), []parser.Exclusion{{Span: gap, Reason: "test"}}, parser.Options{})
	if err != nil {
		t.Fatal(err)
	}
	cur := c.Cursor()
	tables, r, err := table.Parse(t.Context(), v, table.Schema{Fields: 2, Skip: func(l parser.Fragment) bool { return l.Text() == "header" }})
	if err != nil || len(tables) != 1 || tables[0].Len() != 1 || len(r.Diagnostics()) != 1 || r.Diagnostics()[0].Line != 3 {
		t.Fatalf("wrong origin metadata: %v, %v", r.Diagnostics(), err)
	}
	cell, _ := slices.Collect(tables[0].Rows())[0].Cell(1)
	parts := slices.Collect(cell.Parts())
	spans := slices.Collect(parts[0].Spans())
	if cell.Text() != "synchronized" || len(spans) != 2 || spans[0].Text() != "sync" || spans[1].Text() != "hronized" || parts[0].LineNumber() != 2 || cur.UnparsedText() != source {
		t.Fatal("non-contiguous source was lost")
	}
}

func TestParse_ownership(t *testing.T) {
	t.Parallel()
	s := table.Schema{Starts: []int{0, 3}, Headers: [][]string{{"ID", "Name"}}}
	s.End = func(l parser.Fragment) bool {
		s.Starts[1] = 99
		s.Headers[0][0] = "Other"
		return l.Text() == "end"
	}
	tables := parse(t, "ID Name\n01 test\nend\nID Name\n02 test", s)
	if len(tables) != 2 || tables[0].Len() != 1 || tables[1].Len() != 1 {
		t.Fatal("callbacks mutated layout")
	}
	rows := tables[0].Rows()
	tables[0] = table.Table{}
	for row := range rows {
		if pos, _ := row.Columns().Start(1); pos != 3 {
			t.Fatal("row lost captured layout")
		}
	}
}

func TestParse_redaction(t *testing.T) {
	t.Parallel()
	const marker = "DO_NOT_DISPLAY_92"
	tables := parse(t, "01 "+marker+"\n", table.Schema{Fields: 2})
	row := slices.Collect(tables[0].Rows())[0]
	cell, _ := row.Cell(1)
	group := struct {
		t table.Table
		r table.Row
		c table.Cell
	}{tables[0], row, cell}
	var out strings.Builder
	for _, value := range []any{tables, tables[0], &tables[0], row, cell, &cell, group} {
		for _, verb := range []string{"%s", "%q", "%v", "%+v", "%#v", "%x"} {
			fmt.Fprintf(&out, verb, value)
		}
		slog.New(slog.NewTextHandler(&out, nil)).InfoContext(t.Context(), "sample", "value", value)
		slog.New(slog.NewJSONHandler(&out, nil)).InfoContext(t.Context(), "sample", "value", value)
	}
	if strings.Contains(out.String(), marker) || strings.Contains(out.String(), fmt.Sprintf("%x", marker)) {
		t.Fatal("logging exposed a cell")
	}
}

func ExampleParse() {
	ctx := context.Background()
	c, err := parser.New(ctx, "Port   Description\nP1     first\n       rack\nPort Description\nP2   second\n", parser.Limits{})
	if err != nil {
		fmt.Println(err)
		return
	}
	s := table.Schema{
		Headers:      [][]string{{"Port", "Description"}},
		Continuation: func(l parser.Fragment) (int, bool) { return 1, strings.HasPrefix(l.Text(), " ") },
	}
	tables, report, err := table.Parse(ctx, c.View(), s)
	if err != nil || !report.Complete() {
		fmt.Println("incomplete table")
		return
	}
	for _, block := range tables {
		for row := range block.Rows() {
			id, _ := row.Cell(0)
			description, _ := row.Cell(1)
			fmt.Println(id.Text(), description.Text())
		}
	}
	// Output:
	// P1 first rack
	// P2 second
}

func TestParse_ChangedLeadingLabel(t *testing.T) {
	t.Parallel()
	v := view(t, "Port  State\n1     up\nSlot  Status\n2     bad\nPort  State\n3     down")
	schema := table.Schema{
		Headers:  [][]string{{"Port", "State"}},
		IsHeader: func(line parser.Fragment) bool { return line.Text() == "Slot  Status" },
	}
	tables, r, err := table.Parse(t.Context(), v, schema)
	if err != nil || len(tables) != 2 || tables[0].Len() != 1 || tables[1].Len() != 1 {
		t.Fatalf("tables %v, err %v", tables, err)
	}
	if d := r.Diagnostics(); len(d) != 1 || d[0].Line != 3 || d[0].Code != table.CodeHeader {
		t.Fatalf("bad diagnostics %v", d)
	}
	schema.Headers = nil
	schema.Fields = 2
	if _, _, err := table.Parse(t.Context(), v, schema); !errors.Is(err, parser.ErrInvalidRules) {
		t.Fatal(err)
	}
}
