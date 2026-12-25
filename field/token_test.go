package field_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/gatework/parser"
	"github.com/gatework/parser/field"
)

func source(tb testing.TB, s string) parser.View {
	tb.Helper()
	c, err := parser.New(tb.Context(), s, parser.Limits{})
	if err != nil {
		tb.Fatal(err)
	}
	return c.View()
}

func fragment(tb testing.TB, s string) parser.Fragment {
	tb.Helper()
	v := source(tb, s)
	f, ok := v.Fragment(0, len(s))
	if !ok {
		tb.Fatal("could not select source")
	}
	return f
}

func TestSplit(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name   string
		text   string
		escape byte
		want   []string
		quoted []bool
	}{
		{name: "blank", text: " \t\r\n "},
		{name: "empty quoted field", text: "x\t''   \"\"  ", want: []string{"x", "", ""}, quoted: []bool{false, true, true}},
		{name: "opposite quotes", text: "'a \"b\"' \"c' d\"", want: []string{"a \"b\"", "c' d"}, quoted: []bool{true, true}},
		{name: "mixed", text: "pre'one two'\"three\"post ''x 'a''b' 'a'bc'd'", want: []string{"preone twothreepost", "x", "ab", "abcd"}, quoted: []bool{true, true, true, true}},
		{name: "arbitrary bytes", text: "\xff '中\x00\xfe'\n\x00", want: []string{"\xff", "中\x00\xfe", "\x00"}, quoted: []bool{false, true, false}},
		{name: "embedded endings", text: "a\r\n\"b\rc\n\"\td", want: []string{"a", "b\rc\n", "d"}, quoted: []bool{false, true, false}},
		{name: "no escapes", text: "c:\\tmp\\", want: []string{"c:\\tmp\\"}, quoted: []bool{false}},
		{name: "escapes", text: "a\\ b \"a\\\"b\" \\'test \\\\ 'x\\'y'", escape: '\\', want: []string{"a b", "a\"b", "'test", "\\", "x'y"}, quoted: []bool{false, true, false, false, true}},
		{name: "alternate escape", text: "x^ y z^^", escape: '^', want: []string{"x y", "z^"}, quoted: []bool{false, false}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			const prefix = "outside\n  "
			in := fragment(t, prefix+tt.text+" extra")
			f, _ := in.Slice(len(prefix), len(prefix)+len(tt.text))
			got, report, err := field.Split(t.Context(), f, field.Lexicon{Escape: tt.escape})
			if err != nil || !report.Complete() || len(got) != len(tt.want) {
				t.Fatalf("tokens=%v diagnostics=%v err=%v", got, report.Diagnostics(), err)
			}
			prev := len(prefix)
			for i, tok := range got {
				if tok.Value() != tt.want[i] || tok.Quoted() != tt.quoted[i] {
					t.Fatalf("token %d value %q quoted %v", i, tok.Value(), tok.Quoted())
				}
				s := tok.Source()
				if s.StartByte() < prev || s.EndByte() > f.EndByte() || s.Text() == "" || in.Text()[s.StartByte():s.EndByte()] != s.Text() {
					t.Fatalf("invalid token source %v", s)
				}
				spans := slices.Collect(s.Spans())
				if len(spans) != 1 || spans[0].Text() != s.Text() || spans[0].LineNumber() < 2 {
					t.Fatalf("incorrect provenance %v", spans)
				}
				prev = s.EndByte()
			}
		})
	}
}

func TestSplitIncomplete(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name string
		word string
		code parser.Code
	}{
		{name: "double quote", word: "\"broken", code: field.CodeUnclosedQuote},
		{name: "embedded quote", word: "pre'broken", code: field.CodeUnclosedQuote},
		{name: "terminal escape", word: "path\\", code: field.CodeDanglingEscape},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := fragment(t, "valid\r\n "+tt.word)
			for _, strict := range []bool{false, true} {
				tokens, report, err := field.Split(t.Context(), f, field.Lexicon{Escape: '\\', Options: parser.Options{Strict: strict}})
				if strict {
					if tokens != nil || !errors.Is(err, parser.ErrIncomplete) {
						t.Fatalf("strict result %v err %v", tokens, err)
					}
				} else if err != nil || len(tokens) != 1 || tokens[0].Value() != "valid" {
					t.Fatalf("partial result %v err %v", tokens, err)
				}
				d := report.Diagnostics()
				if len(d) != 1 || d[0].Line != 2 || d[0].Code != tt.code || d[0].At.Text() != tt.word {
					t.Fatalf("diagnostics %v", d)
				}
			}
		})
	}
}

func TestSplitFailures(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	f := fragment(t, "x y")
	for _, tc := range []struct {
		name string
		lex  field.Lexicon
		want error
	}{
		{name: "limit", lex: field.Lexicon{Options: parser.Options{MaxItems: 1}}, want: parser.ErrLimit},
		{name: "negative", lex: field.Lexicon{Options: parser.Options{MaxDiagnostics: -1}}, want: parser.ErrInvalidLimits},
		{name: "quote escape", lex: field.Lexicon{Escape: '\''}, want: parser.ErrInvalidRules},
		{name: "space escape", lex: field.Lexicon{Escape: ' '}, want: parser.ErrInvalidRules},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got, _, err := field.Split(t.Context(), f, tc.lex); got != nil || !errors.Is(err, tc.want) {
				t.Fatalf("got %v err %v", got, err)
			}
		})
	}
	if got, _, err := field.Split(ctx, f, field.Lexicon{}); got != nil || !errors.Is(err, context.Canceled) {
		t.Fatalf("pre-canceled got %v err %v", got, err)
	}
	var zero field.Token
	if zero.Value() != "" || zero.Quoted() || zero.Source().Text() != "" {
		t.Fatal("invalid zero token")
	}
	long := "'" + strings.Repeat("x", 70<<10) + "'"
	got, report, err := field.Split(t.Context(), fragment(t, long), field.Lexicon{})
	if err != nil || !report.Complete() || len(got) != 1 || got[0].Source().Text() != long {
		t.Fatalf("long token got %v err %v", got, err)
	}
}
