package config_test

import (
	"context"
	"errors"
	"iter"
	"slices"
	"strings"
	"testing"

	"github.com/gatework/parser"
	"github.com/gatework/parser/config"
)

func source(tb testing.TB, text string) parser.View {
	tb.Helper()
	c, err := parser.New(tb.Context(), text, parser.Limits{})
	if err != nil {
		tb.Fatal(err)
	}
	return c.View()
}

func parse(t *testing.T, text string, g config.Grammar) *config.Tree {
	t.Helper()
	tree, report, err := config.Parse(t.Context(), source(t, text), g)
	if err != nil || !report.Complete() || tree == nil {
		t.Fatalf("expected complete tree, got %v, %v", err, report.Diagnostics())
	}
	return tree
}

func headers(nodes iter.Seq[config.Node]) []string {
	var out []string
	for n := range nodes {
		out = append(out, n.Statement().Header().Text())
	}
	return out
}

func reset(line parser.Fragment) bool { return strings.TrimSpace(line.Text()) == "#" }

func pairs() []config.Pair {
	return []config.Pair{{Open: "config", Close: "end"}, {Open: "edit", Close: "next"}}
}

func literal(header parser.Fragment) func(parser.Fragment) bool {
	end, ok := strings.CutPrefix(strings.TrimSpace(header.Text()), "literal ")
	if !ok {
		return nil
	}
	return func(line parser.Fragment) bool { return line.Text() == end }
}

func TestParse(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name, text string
		grammar    config.Grammar
		want       []string
	}{
		{name: "empty"},
		{name: "blank", text: " \n\r\t\r\n"},
		{name: "flat", text: "first\r second \r\n\n\tthird\xff\x00\n", want: []string{"first", "second", "third\xff\x00"}},
		{name: "quotes and escapes", text: "set x \"a\\\"b\r\n#\rc\"\nnext \\n\n  z 'unter\nminated'\n", grammar: config.Grammar{Escape: '\\', Reset: reset}, want: []string{"set x \"a\\\"b\r\n#\rc\"", "next \\n", "z 'unter\nminated'"}},
		{name: "escaped physical break", text: "left \\\r\n  right \r\nother\n", grammar: config.Grammar{Escape: '\\'}, want: []string{"left \\\r\n  right", "other"}},
		{name: "escaped blank line", text: "left \\\r\n\nother", grammar: config.Grammar{Escape: '\\'}, want: []string{"left \\\r\n", "other"}},
		{name: "opaque", text: "a\nliteral ^\r\n\"}\n#\n\n^\nb", grammar: config.Grammar{Opaque: literal, Reset: reset}, want: []string{"a", "literal ^", "b"}},
		{name: "literal braces", text: "a { b; }\n", want: []string{"a { b; }"}},
		{name: "pair boundaries", text: "editing 3\nnext hop\nEND", grammar: config.Grammar{Pairs: pairs()}, want: []string{"editing 3", "next hop", "END"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			tree := parse(t, tt.text, tt.grammar)
			if tree.Len() != len(tt.want) || !slices.Equal(headers(tree.Roots()), tt.want) {
				t.Errorf("got %#v", headers(tree.Roots()))
			}
		})
	}
}

func TestParse_Indent(t *testing.T) {
	t.Parallel()
	g := config.Grammar{
		Indent: true, Reset: reset, Opaque: literal,
		Skip: func(l parser.Fragment) bool { return strings.HasPrefix(strings.TrimSpace(l.Text()), "!") },
	}
	tree := parse(t, "  root\r\n   child\r! note \n \t  leaf\n\n   second\n#\n      global\n\tliteral .\r\n  'x\n#\r.\n    tail", g)
	if got := headers(tree.Roots()); !slices.Equal(got, []string{"root", "global", "literal .", "tail"}) {
		t.Fatal(got)
	}
	root, ok := tree.Find("root")
	if !ok || !slices.Equal(headers(root.Walk()), []string{"child", "leaf", "second"}) {
		t.Fatal("wrong indent nesting")
	}
	if root.Fragment().Text() != "root\r\n   child\r! note \n \t  leaf\n\n   second" {
		t.Fatal("subtree changed bytes")
	}
	leaf, ok := tree.Find("root", "child", "leaf")
	if !ok || leaf.Statement().Fragment().LineNumber() != 4 {
		t.Fatal("lost source numbering")
	}
	block, ok := tree.Find("literal .")
	if !ok || block.Statement().Fragment().Text() != "literal .\r\n  'x\n#\r." {
		t.Fatal("opaque block was interpreted or truncated")
	}
}

func TestParse_Pairs(t *testing.T) {
	t.Parallel()
	for _, indent := range []bool{false, true} {
		g := config.Grammar{Indent: indent, Pairs: pairs()}
		const text = "config list\n edit 1\n  set x\n next\n edit 1\n  set y\n next\nend\nout"
		tree := parse(t, text, g)
		if got := headers(tree.Roots()); !slices.Equal(got, []string{"config list", "out"}) {
			t.Fatal(got)
		}
		item, ok := tree.Find("config list", "edit 1", "set y")
		if !ok || item.Depth() != 2 {
			t.Fatal("later matching path missing")
		}
		p, ok := item.Parent()
		if !ok || p.Fragment().Text() != "edit 1\n  set y\n next" {
			t.Fatal("incorrect pair span")
		}
		closeAt, ok := p.Closing()
		if !ok || closeAt.Text() != "next" || closeAt.LineNumber() != 7 {
			t.Fatal("incorrect close")
		}
		root, ok := p.Parent()
		if !ok || root.Fragment().Text() != strings.TrimSuffix(text, "\nout") {
			t.Fatal("wrong root extent")
		}
	}
}

func TestParse_SharedCloser(t *testing.T) {
	t.Parallel()
	g := config.Grammar{Pairs: []config.Pair{{Open: "a", Close: "done"}, {Open: "b", Close: "done"}}}
	tree := parse(t, "a\nb\ninside\ndone\noutside\ndone\ntail", g)
	if _, ok := tree.Find("a", "b", "inside"); !ok {
		t.Fatal("missing nested block")
	}
	if _, ok := tree.Find("a", "outside"); !ok {
		t.Fatal("closer also closed an outer scope")
	}
	if _, ok := tree.Find("tail"); !ok {
		t.Fatal("closer left an outer scope open")
	}
}

func TestParse_Braces(t *testing.T) {
	t.Parallel()
	const text = "a { b; c; }"
	v := source(t, text)
	tree, report, err := config.Parse(t.Context(), v, config.Grammar{Braces: true})
	if err != nil || !report.Complete() {
		t.Fatal(err, report.Diagnostics())
	}
	a, ok := tree.Find("a")
	if !ok || a.Statement().Fragment().Text() != "a {" || a.Fragment().Text() != text {
		t.Fatal("opening vs subtree span")
	}
	b, _ := tree.Find("a", "b")
	c, ok := tree.Find("a", "c")
	f := c.Statement().Fragment()
	if !ok || f.StartByte() != 7 || f.EndByte() != 9 || f.Text() != "c;" {
		t.Fatal("wrong statement span")
	}
	coverage := v.Coverage()
	if err := coverage.Mark(b.Statement().Fragment()); err != nil {
		t.Fatal(err)
	}
	var remaining strings.Builder
	for r := range coverage.Remaining() {
		remaining.WriteString(r.Text())
	}
	if remaining.String() != "a {  c; }" || v.Content().Cursor().UnparsedText() != text {
		t.Fatal("partial mark consumed adjacent data")
	}
}

func TestParse_BraceLexing(t *testing.T) {
	t.Parallel()
	g := config.Grammar{Braces: true, Escape: '\\', Opaque: literal}
	const body = "\n  literal .\r\n}\n;{ \"\n.\n"
	const text = "a\n{ empty{}; set 'a;{b}'; group { set \"x\\\";\\}y\"; k\\;v; } desc\n more;" + body + "}; tail;"
	tree := parse(t, text, g)
	if got := headers(tree.Walk()); !slices.Equal(got, []string{"a", "empty", "set 'a;{b}'", "group", "set \"x\\\";\\}y\"", "k\\;v", "desc\n more", "literal .", "tail"}) {
		t.Fatal(got)
	}
	a, _ := tree.Find("a")
	if closer, ok := a.Closing(); !ok || closer.Text() != "};" {
		t.Fatal("missing semicolon after closing brace")
	}
	empty, ok := tree.Find("a", "empty")
	if !ok || empty.Fragment().Text() != "empty{};" || len(headers(empty.Children())) != 0 {
		t.Fatal("empty block malformed")
	}
	if got := headers(a.Children()); !slices.Equal(got, []string{"empty", "set 'a;{b}'", "group", "desc\n more", "literal ."}) {
		t.Fatal(got)
	}
}

func TestParse_Recovery(t *testing.T) {
	t.Parallel()
	braces := config.Grammar{Braces: true}
	keywords := config.Grammar{Pairs: pairs(), Reset: reset}
	for _, tt := range []struct {
		name, text string
		grammar    config.Grammar
		code       parser.Code
		line       int
		want       []string
	}{
		{"unfinished quote", "ok\r\nbroken 'unclosed\ntext", config.Grammar{}, config.CodeUnclosedQuote, 2, []string{"ok"}},
		{"trailing escape", "ok\nnext \\", config.Grammar{Escape: '\\'}, config.CodeTrailingEscape, 2, []string{"ok"}},
		{"unterminated literal", "ok\nliteral .\npayload", config.Grammar{Opaque: literal}, config.CodeUnclosedOpaque, 2, []string{"ok"}},
		{"truncated subtree", "ok;\n bad { child; nested { c; }", braces, config.CodeUnclosedBlock, 2, []string{"ok"}},
		{"missing header", "ok; { hidden; name { deeper; } } after;", braces, config.CodeMissingHeader, 1, []string{"ok", "after"}},
		{"missing terminator", "root { ok; bad } after;", braces, config.CodeMissingTerminator, 1, []string{"root", "ok", "after"}},
		{"partial final", "ok; broken", braces, config.CodeMissingTerminator, 1, []string{"ok"}},
		{"stray brace", "ok; } good;", braces, config.CodeUnexpectedClose, 1, []string{"ok", "good"}},
		{"unclosed pair at reset", "ok\nedit bad\nchild\n#\nafter", keywords, config.CodeUnclosedBlock, 2, []string{"ok", "after"}},
		{"mismatch", "config list\nkeep\nedit bad\nchild\nend\nafter", keywords, config.CodeMismatchedClose, 5, []string{"config list", "keep", "after"}},
		{"unknown closer", "next\nkeep", keywords, config.CodeUnexpectedClose, 1, []string{"keep"}},
		{"stray closer in scope", "edit x\nend\nkeep\nnext", keywords, config.CodeUnexpectedClose, 2, []string{"edit x", "keep"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			v := source(t, tt.text)
			for _, strict := range []bool{false, true} {
				g := tt.grammar
				g.Options.Strict = strict
				tree, r, err := config.Parse(t.Context(), v, g)
				issues := r.Diagnostics()
				if r.Complete() || len(issues) != 1 || issues[0].Code != tt.code || issues[0].Line != tt.line || issues[0].At.View() != v {
					t.Fatalf("issues=%v, err=%v", issues, err)
				}
				if strict {
					if tree != nil || !errors.Is(err, parser.ErrIncomplete) {
						t.Fatal("strict mode returned partial results")
					}
				} else if err != nil || tree == nil || !slices.Equal(headers(tree.Walk()), tt.want) {
					t.Fatalf("unexpected partial tree %v, %v", tree, err)
				}
			}
		})
	}
}

func TestParse_RejectsRulesAndLimits(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name, text string
		g          config.Grammar
		want       error
		resource   parser.Resource
	}{
		{"negative depth", "", config.Grammar{MaxDepth: -1}, parser.ErrInvalidLimits, ""},
		{"negative budget", "", config.Grammar{Options: parser.Options{MaxItems: -1}}, parser.ErrInvalidLimits, ""},
		{"ambiguous modes", "", config.Grammar{Indent: true, Braces: true}, parser.ErrInvalidRules, ""},
		{"invalid escape", "", config.Grammar{Escape: ';', Braces: true}, parser.ErrInvalidRules, ""},
		{"empty keyword", "", config.Grammar{Pairs: []config.Pair{{Open: "a"}}}, parser.ErrInvalidRules, ""},
		{"ambiguous keyword", "", config.Grammar{Pairs: []config.Pair{{Open: "a", Close: "b"}, {Open: "b", Close: "c"}}}, parser.ErrInvalidRules, ""},
		{"depth", "a{ b; }", config.Grammar{Braces: true, MaxDepth: 1}, parser.ErrLimit, parser.ResourceDepth},
		{"malformed depth", "{{}}", config.Grammar{Braces: true, MaxDepth: 1}, parser.ErrLimit, parser.ResourceDepth},
		{"default depth", strings.Repeat("a{", config.DefaultMaxDepth+1), config.Grammar{Braces: true}, parser.ErrLimit, parser.ResourceDepth},
		{"item budget", "a;b;", config.Grammar{Braces: true, Options: parser.Options{MaxItems: 1}}, parser.ErrLimit, parser.ResourceItems},
		{"discarded budget", "edit x\n#\ny", config.Grammar{Pairs: pairs(), Reset: reset, Options: parser.Options{MaxItems: 1}}, parser.ErrLimit, parser.ResourceItems},
		{"diagnostic budget", "}}", config.Grammar{Braces: true, Options: parser.Options{MaxDiagnostics: 1}}, parser.ErrLimit, parser.ResourceDiagnostics},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			tree, _, err := config.Parse(t.Context(), source(t, tt.text), tt.g)
			if tree != nil || !errors.Is(err, tt.want) {
				t.Fatalf("tree=%v error=%v", tree, err)
			}
			if tt.resource != "" {
				limit, ok := errors.AsType[*parser.LimitError](err)
				if !ok || limit.Resource != tt.resource || limit.Observed != limit.Limit+1 {
					t.Fatalf("invalid limit: %v", err)
				}
			}
		})
	}
}

func TestParse_Cancellation(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	v := source(t, "one\ntwo\n")
	count := 0
	g := config.Grammar{Skip: func(parser.Fragment) bool { count++; cancel(); return true }}
	for range 2 {
		tree, _, err := config.Parse(ctx, v, g)
		if tree != nil || !errors.Is(err, context.Canceled) || count != 1 {
			t.Fatal("failed to stop on cancellation")
		}
	}
}
