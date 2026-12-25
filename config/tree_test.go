package config_test

import (
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"testing"

	"github.com/gatework/parser"
	"github.com/gatework/parser/config"
)

func TestTree_Zero(t *testing.T) {
	t.Parallel()
	var tree config.Tree
	if tree.Len() != 0 || len(headers(tree.Roots()))+len(headers(tree.Walk())) != 0 {
		t.Fatal("expected empty tree")
	}
	n, ok := tree.Find("missing")
	if ok || n.Depth() != -1 || n.Path() != nil || n.Fragment().Text() != "" {
		t.Fatal("expected empty node")
	}
	if _, ok := n.Parent(); ok {
		t.Fatal("unexpected parent")
	}
	if _, ok := n.Closing(); ok {
		t.Fatal("unexpected closer")
	}
	if n.Statement() != (config.Statement{}) || len(headers(n.Children()))+len(headers(n.Walk())) != 0 {
		t.Fatal("unexpected statement or descendants")
	}
}

func TestTree_Find(t *testing.T) {
	t.Parallel()
	tree := parse(t, "a{x;} a{b{c;} d;} a{b{c;}}", config.Grammar{Braces: true})
	for _, path := range [][]string{nil, {"a", "c"}, {"b"}, {"a", "x", "c"}, {"a", "d", "c"}} {
		if _, ok := tree.Find(path...); ok {
			t.Fatalf("unexpected match %v", path)
		}
	}
	n, ok := tree.Find("a", "b", "c")
	if !ok || n.Fragment().StartByte() != 10 {
		t.Fatal("expected first complete path")
	}
	path := n.Path()
	path[0] = "changed"
	roots := tree.Roots()
	*tree = config.Tree{}
	if !slices.Equal(n.Path(), []string{"a", "b", "c"}) {
		t.Fatal("caller invalidated a node")
	}
	for root := range roots {
		if _, ok := root.Parent(); ok || root.Depth() != 0 || root.Fragment().Text() != "a{x;}" {
			t.Fatal("incorrect root")
		}
		break
	}
	if !slices.Equal(headers(roots), []string{"a", "a", "a"}) {
		t.Fatal("caller invalidated an iterator")
	}
}

func TestTree_ConcurrentReaders(t *testing.T) {
	t.Parallel()
	tree := parse(t, "a{b{c; d;} e;}", config.Grammar{Braces: true})
	nodes := tree.Walk()
	for range 4 {
		t.Run("reader", func(t *testing.T) {
			t.Parallel()
			n, ok := tree.Find("a", "b")
			if !ok || !slices.Equal(headers(n.Children()), []string{"c", "d"}) {
				t.Fatal("inconsistent children")
			}
			if !slices.Equal(headers(nodes), []string{"a", "b", "c", "d", "e"}) {
				t.Fatal("inconsistent traversal")
			}
		})
	}
}

func TestStatement_ProjectedView(t *testing.T) {
	t.Parallel()
	const prefix, gap = "ignore\r\n", "<gap>"
	const text = prefix + "parent { left" + gap + "right; }"
	c := source(t, text).Content()
	i := strings.Index(text, gap)
	hidden, _ := c.Bytes(0, len(prefix))
	middle, _ := c.Bytes(i, i+len(gap))
	v, err := c.Exclude(t.Context(), []parser.Exclusion{{Span: hidden}, {Span: middle}}, parser.Options{})
	if err != nil {
		t.Fatal(err)
	}
	tree, report, err := config.Parse(t.Context(), v, config.Grammar{Braces: true})
	if err != nil || !report.Complete() {
		t.Fatal(err, report.Diagnostics())
	}
	n, ok := tree.Find("parent", "leftright")
	f := n.Statement().Fragment()
	if !ok || f.LineNumber() != 2 || f.View() != v || f.Text() != "leftright;" {
		t.Fatal("incorrect projected statement")
	}
	spans := slices.Collect(f.Spans())
	if len(spans) != 2 || spans[0].Text() != "left" || spans[0].EndByte() != i ||
		spans[1].Text() != "right;" || spans[1].StartByte() != i+len(gap) {
		t.Fatal("lost original ranges")
	}
}

func TestTree_Redaction(t *testing.T) {
	t.Parallel()
	const marker = "sensitive-device-text"
	tree := parse(t, "a { "+marker+"; }", config.Grammar{Braces: true})
	n, ok := tree.Find("a", marker)
	if !ok {
		t.Fatal("missing statement")
	}
	s := n.Statement()
	hidden := struct {
		tree config.Tree
		node config.Node
		stmt config.Statement
	}{*tree, n, s}
	var buf strings.Builder
	log := slog.New(slog.NewJSONHandler(&buf, nil))
	for _, value := range []any{tree, *tree, n, s, hidden} {
		for _, format := range []string{"%v", "%+v", "%#v", "%s", "%q", "%x"} {
			fmt.Fprintf(&buf, format, value)
		}
		log.InfoContext(t.Context(), "parsed", slog.Any("value", value))
	}
	if strings.Contains(buf.String(), marker) {
		t.Fatal("formatting exposed source text")
	}
}
