package config

import (
	"fmt"
	"iter"
	"log/slog"

	"github.com/gatework/parser"
)

// Node is a lightweight handle to one statement in a Tree. The zero value
// is absent, with depth -1, no relatives and empty fragments.
type Node struct {
	data *index
	pos  int
}

// Depth returns the number of ancestors. Roots have depth zero.
func (n Node) Depth() int {
	if n.data == nil {
		return -1
	}
	return n.data.nodes[n.pos].depth
}

// Parent returns the direct ancestor, or false for a root or absent node.
func (n Node) Parent() (Node, bool) {
	if n.data != nil {
		if i := n.data.nodes[n.pos].parent; i >= 0 {
			return Node{data: n.data, pos: i}, true
		}
	}
	return Node{}, false
}

// Children returns the immediate children in source order.
func (n Node) Children() iter.Seq[Node] {
	return n.data.walk(n.pos+1, n.after(), false)
}

// Walk returns every descendant in preorder, excluding the receiver.
func (n Node) Walk() iter.Seq[Node] {
	return n.data.walk(n.pos+1, n.after(), true)
}

// Path returns a fresh slice of exact header texts from root through n.
// The strings share the source and can contain credentials.
func (n Node) Path() []string {
	if n.data == nil {
		return nil
	}
	path := make([]string, n.Depth()+1)
	for i := n.pos; i >= 0; {
		e := n.data.nodes[i]
		path[e.depth] = n.data.view.Text()[e.start:e.headerEnd]
		i = e.parent
	}
	return path
}

// Statement returns this node's command, excluding its children.
func (n Node) Statement() Statement {
	if n.data == nil {
		return Statement{}
	}
	e := n.data.nodes[n.pos]
	return Statement{header: n.data.fragment(e.start, e.headerEnd), fragment: n.data.fragment(e.start, e.end)}
}

// Fragment returns the entire subtree from the first command byte through
// the last descendant or closing delimiter. It includes intervening trivia.
func (n Node) Fragment() parser.Fragment {
	if n.data == nil {
		return parser.Fragment{}
	}
	e := n.data.nodes[n.pos]
	return n.data.fragment(e.start, e.extent)
}

// Closing returns an explicit closing keyword or brace, including an
// immediately following semicolon, if present.
func (n Node) Closing() (parser.Fragment, bool) {
	if n.data != nil {
		e := n.data.nodes[n.pos]
		if e.closeStart != 0 {
			return n.data.fragment(e.closeStart, e.extent), true
		}
	}
	return parser.Fragment{}, false
}

// Format prints only the depth and statement location.
func (n Node) Format(f fmt.State, _ rune) {
	_, _ = fmt.Fprintf(f, "config.Node{depth: %d, statement: %v}", n.Depth(), n.Statement())
}

// LogValue returns only the depth and statement location.
func (n Node) LogValue() slog.Value {
	return slog.GroupValue(slog.Int("depth", n.Depth()), slog.Any("statement", n.Statement()))
}

func (n Node) after() int {
	if n.data == nil {
		return 0
	}
	return n.data.nodes[n.pos].after
}

// Statement is one command with its syntax preserved. Its zero value is empty.
type Statement struct {
	header, fragment parser.Fragment
}

// Header returns the command without surrounding horizontal space, the
// opening brace or the semicolon. For opaque commands it is the opening line.
func (s Statement) Header() parser.Fragment { return s.header }

// Fragment returns the command including its terminator or opening brace.
// An opaque command spans its entire body and closing line.
func (s Statement) Fragment() parser.Fragment { return s.fragment }

// Format prints the statement location without the command.
func (s Statement) Format(f fmt.State, _ rune) {
	_, _ = fmt.Fprintf(f, "config.Statement{%v}", s.fragment)
}

// LogValue returns only the statement location.
func (s Statement) LogValue() slog.Value {
	return slog.GroupValue(slog.Any("source", s.fragment))
}
