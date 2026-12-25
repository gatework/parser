package config_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/gatework/parser"
	"github.com/gatework/parser/config"
)

func FuzzConfig(f *testing.F) {
	f.Add("", byte(0))
	f.Add("line\n\"wrapped\r\ntext\" \\\n z", byte(0))
	f.Add("x\r y\n\t z\x00\xff\r#\r\nk", byte(1))
	f.Add("a { b; c; d { v \"x;\\\"}\"; }; }", byte(2))
	f.Add("a { { x; } y; } truncated {", byte(2))
	f.Add("edit 1\nliteral .\nnext\n#\n.\nnext", byte(3))
	f.Add("config x\n edit y\n  a\nend\nb", byte(4))
	f.Fuzz(func(t *testing.T, text string, mode byte) {
		if len(text) > 8<<10 {
			t.Skip()
		}
		g := config.Grammar{Escape: '\\', Opaque: literal, Reset: reset}
		switch mode % 5 {
		case 1:
			g.Indent = true
		case 2:
			g.Braces = true
		case 3, 4:
			g.Pairs = pairs()
			g.Indent = mode%5 == 4
		}
		view := source(t, text)
		tree, report, err := config.Parse(t.Context(), view, g)
		if err != nil {
			if !errors.Is(err, parser.ErrLimit) || tree != nil {
				t.Fatal(tree, err)
			}
			return
		}
		if !report.Complete() {
			g.Options.Strict = true
			strict, issues, err := config.Parse(t.Context(), view, g)
			if strict != nil || !errors.Is(err, parser.ErrIncomplete) || !slices.Equal(issues.Diagnostics(), report.Diagnostics()) {
				t.Fatal("strict mode changed structural diagnostics")
			}
		}
		checkTree(t, tree, view)
	})
}

func checkTree(t *testing.T, tree *config.Tree, v parser.View) {
	t.Helper()
	visited, end := 0, 0
	stack := slices.Collect(tree.Roots())
	slices.Reverse(stack)
	for n := range tree.Walk() {
		if len(stack) == 0 || stack[len(stack)-1] != n {
			t.Fatal("roots and children disagree with preorder traversal")
		}
		stack = stack[:len(stack)-1]
		children := slices.Collect(n.Children())
		slices.Reverse(children)
		stack = append(stack, children...)

		h, s, extent := n.Statement().Header(), n.Statement().Fragment(), n.Fragment()
		if h.View() != v || s.View() != v || extent.View() != v ||
			h.StartByte() != s.StartByte() || s.StartByte() != extent.StartByte() ||
			s.StartByte() < end || h.StartByte() >= h.EndByte() ||
			h.EndByte() > s.EndByte() || s.EndByte() > extent.EndByte() || extent.EndByte() > v.Len() {
			t.Fatal("invalid statement boundaries", h, s, extent)
		}
		if p, ok := n.Parent(); ok {
			if n.Depth() != p.Depth()+1 || s.StartByte() < p.Statement().Fragment().EndByte() ||
				extent.EndByte() > p.Fragment().EndByte() {
				t.Fatal("inconsistent nesting")
			}
		} else if n.Depth() != 0 {
			t.Fatal("orphan")
		}
		if c, ok := n.Closing(); ok && (c.StartByte() < s.EndByte() || c.EndByte() != extent.EndByte()) {
			t.Fatal("invalid closing span")
		}
		end = s.EndByte()
		visited++
	}
	if visited != tree.Len() || len(stack) != 0 {
		t.Fatal("incomplete traversal")
	}
}
