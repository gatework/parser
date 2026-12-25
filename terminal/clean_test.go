package terminal_test

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/gatework/parser"
	"github.com/gatework/parser/terminal"
)

func source(tb testing.TB, raw string) parser.Content {
	tb.Helper()
	c, err := parser.New(tb.Context(), raw, parser.Limits{})
	if err != nil {
		tb.Fatal(err)
	}
	return c
}

func TestClean(t *testing.T) {
	t.Parallel()
	const raw = "\n\x1b[31m> show\x1b[0m \r\nab--\x1b[mMore--cd\r\n  --More--\t\n\x00漢\bxy\b\b\xff\b!\r  >  \n\r"
	c := source(t, raw)
	var calls []string
	match := func(s string) bool { calls = append(calls, s); return true }
	v, report, err := terminal.Clean(t.Context(), c, terminal.Rules{
		Echo: match, Prompt: match, Pager: regexp.MustCompile("--More--"), StripNUL: true,
	})
	if err != nil || !report.Complete() || v.Text() != "\nabcd\r\n!\r\r" || v.Content() != c || c.Text() != raw {
		t.Fatalf("visible = %q, error %v", v.Text(), err)
	}
	if !slices.Equal(calls, []string{"> show", ">"}) {
		t.Fatalf("calls %v", calls)
	}
	seen := map[parser.Code]bool{}
	for _, ex := range v.Exclusions() {
		seen[ex.Reason] = true
	}
	for _, code := range []parser.Code{terminal.CodeColor, terminal.CodeEcho, terminal.CodePager, terminal.CodePrompt, terminal.CodeErasure} {
		if !seen[code] {
			t.Fatalf("missing %v", code)
		}
	}
	line := slices.Collect(v.All())[1]
	spans := slices.Collect(line.Spans())
	if line.LineNumber() != 3 || len(spans) != 2 || spans[0].Text() != "ab" || spans[1].Text() != "cd" {
		t.Fatal("bad source map")
	}
	checkMapping(t, c, v)
}

func TestClean_Controls(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		raw, want string
		faults    int
	}{
		{"\b\b\x00a\rb\n\b", "\x00a\rb\n", 0},
		{"abc\x1b[0m\b\bX", "aX", 0},
		{"a\x1b[38:2:1:2:3m中\bx", "ax", 0},
		{"\x1b[2J\b\n\x1b[1", "\x1b[2J\n\x1b[1", 2},
		{"\x1b]title\x1b[0m\a\x1bPabc\x1b\\", "\x1b]title\x1b[0m\a\x1bPabc\x1b\\", 2},
		{"\x1bXabc\n\x1b7\n\x1b", "\x1bXabc\n\x1b7\n\x1b", 3},
	} {
		c := source(t, tc.raw)
		v, report, err := terminal.Clean(t.Context(), c, terminal.Rules{})
		if err != nil || len(report.Diagnostics()) != tc.faults || v.Text() != tc.want {
			t.Fatalf("clean(%q) = %q, %v, %v", tc.raw, v.Text(), report.Diagnostics(), err)
		}
		checkMapping(t, c, v)
		for _, d := range report.Diagnostics() {
			if d.Code != terminal.CodeUnsupported || d.Line == 0 || d.At.View().Content() != c || d.At.Text()[0] != 0x1b {
				t.Fatal("diagnostic not in original source")
			}
		}
		strict, _, err := terminal.Clean(t.Context(), c, terminal.Rules{Options: parser.Options{Strict: true}})
		if tc.faults != 0 && (strict != (parser.View{}) || !errors.Is(err, parser.ErrIncomplete)) {
			t.Fatal("strict mode accepted unsupported controls")
		}
	}
}

func TestClean_Failures(t *testing.T) {
	t.Parallel()
	c := source(t, "a\x1b[31mb\x1b[0mc\r\n\x1b[H\x1b[J")
	for _, tc := range []struct {
		rules terminal.Rules
		want  error
	}{
		{terminal.Rules{Options: parser.Options{MaxItems: 1}}, parser.ErrLimit},
		{terminal.Rules{Options: parser.Options{MaxDiagnostics: 1}}, parser.ErrLimit},
		{terminal.Rules{Options: parser.Options{MaxDiagnostics: -1}}, parser.ErrInvalidLimits},
		{terminal.Rules{Pager: regexp.MustCompile(".*")}, parser.ErrInvalidRules},
		{terminal.Rules{Pager: regexp.MustCompile(`\b`)}, parser.ErrInvalidRules},
		{terminal.Rules{Pager: regexp.MustCompile("b"), Options: parser.Options{MaxItems: 2}}, parser.ErrLimit},
	} {
		v, _, err := terminal.Clean(t.Context(), c, tc.rules)
		if v != (parser.View{}) || !errors.Is(err, tc.want) {
			t.Fatalf("got %v, want %v", err, tc.want)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	for range 2 {
		v, _, err := terminal.Clean(ctx, c, terminal.Rules{Echo: func(string) bool { cancel(); return false }})
		if v != (parser.View{}) || !errors.Is(err, context.Canceled) {
			t.Fatal("cancelled cleanup returned partial data")
		}
	}
}

func TestClean_Edges(t *testing.T) {
	t.Parallel()
	match := func(s string) bool { return s == ">" }
	rules := terminal.Rules{Echo: match, Prompt: match, Pager: regexp.MustCompile("--More--")}
	for _, pair := range [][2]string{
		{"\r\n>\na\n>\nb\n>\n", "\r\na\n>\nb\n"},
		{"\n\n", "\n\n"}, {">\r", ""}, {"--More--x--More--", "x"}, {"--More--", ""}, {"\x00", "\x00"},
	} {
		v, _, err := terminal.Clean(t.Context(), source(t, pair[0]), rules)
		if err != nil || v.Text() != pair[1] {
			t.Fatalf("clean(%q) = %q, %v", pair[0], v.Text(), err)
		}
	}
}

func checkMapping(t *testing.T, c parser.Content, v parser.View) {
	t.Helper()
	if v.Content() != c {
		t.Fatal("content identity changed")
	}
	var visible strings.Builder
	last := 0
	for _, ex := range v.Exclusions() {
		s := ex.Span
		if s.Content() != c || s.StartByte() < last || s.EndByte() <= s.StartByte() || ex.Reason == "" {
			t.Fatal("invalid exclusion")
		}
		visible.WriteString(c.Text()[last:s.StartByte()])
		last = s.EndByte()
	}
	visible.WriteString(c.Text()[last:])
	if visible.String() != v.Text() {
		t.Fatal("lossy mapping")
	}
	full, _ := v.Fragment(0, v.Len())
	visible.Reset()
	for span := range full.Spans() {
		visible.WriteString(span.Text())
	}
	if visible.String() != v.Text() {
		t.Fatal("fragment mapping failed")
	}
}

func FuzzClean(f *testing.F) {
	f.Add("\x1b[m# show\n\xff\babc--More--\r\n#")
	f.Add("\b\b\r\n\x1b]x\x1b\\\x00\x1b[")
	rules := terminal.Rules{StripNUL: true, Pager: regexp.MustCompile("--More--"),
		Echo:    func(s string) bool { return strings.HasPrefix(s, "# ") },
		Prompt:  func(s string) bool { return s == "#" },
		Options: parser.Options{MaxDiagnostics: 4096}}
	f.Fuzz(func(t *testing.T, s string) {
		if len(s) > 4096 {
			t.Skip()
		}
		c := source(t, s)
		v, _, err := terminal.Clean(t.Context(), c, rules)
		if err != nil {
			t.Fatal(err)
		}
		checkMapping(t, c, v)
	})
}

func ExampleClean() {
	ctx := context.Background()
	c, err := parser.New(ctx, "show\n\x1b[32mup\x1b[0m\n>\n", parser.Limits{})
	if err != nil {
		return
	}
	v, report, err := terminal.Clean(ctx, c, terminal.Rules{
		Echo:   func(s string) bool { return s == "show" },
		Prompt: func(s string) bool { return s == ">" },
	})
	if err != nil || !report.Complete() {
		return
	}
	for line := range v.All() {
		fmt.Println(line.LineNumber(), line.Text())
	}
	// Output: 2 up
}

func BenchmarkClean(b *testing.B) {
	rules := terminal.Rules{Pager: regexp.MustCompile("--More--")}
	for _, tc := range []struct{ name, body string }{{"plain", "up      ethernet\n"}, {"color", "\x1b[32mup\x1b[0m  --More--ethernet\n"}} {
		b.Run(tc.name, func(b *testing.B) {
			c := source(b, strings.Repeat(tc.body, 1000))
			b.SetBytes(int64(len(c.Text())))
			b.ReportAllocs()
			for b.Loop() {
				if _, _, err := terminal.Clean(b.Context(), c, rules); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func TestClean_PrivateControl(t *testing.T) {
	t.Parallel()
	const control = "\x1b[?25l"
	c := source(t, control+"\b\x1b[\x1b[31mred")
	v, r, err := terminal.Clean(t.Context(), c, terminal.Rules{})
	issues := r.Diagnostics()
	if err != nil || len(issues) != 2 || issues[0].At.Text() != control || issues[1].At.Text() != "\x1b[" || v.Text() != control+"\x1b[red" {
		t.Fatalf("control boundaries lost, issues %v, err %v", issues, err)
	}
}
