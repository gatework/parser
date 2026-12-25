package config

import (
	"fmt"
	"iter"
	"log/slog"

	"github.com/gatework/parser"
)

// Tree indexes statements in preorder. Its zero value is empty. The tree
// and all node handles are immutable and safe for concurrent reads.
type Tree struct {
	data *index
}

// Len returns the number of statements, including nested statements.
func (t Tree) Len() int {
	if t.data == nil {
		return 0
	}
	return len(t.data.nodes)
}

// Roots returns top-level nodes, including repeated commands, in source order.
func (t Tree) Roots() iter.Seq[Node] {
	return t.data.walk(0, t.Len(), false)
}

// Walk returns every statement in source order, including roots.
func (t Tree) Walk() iter.Seq[Node] {
	return t.data.walk(0, t.Len(), true)
}

// Find returns the first complete, exact header path starting at a root.
// A partial match under a repeated ancestor does not hide later matches.
// An empty path does not identify a statement.
func (t Tree) Find(path ...string) (Node, bool) {
	if len(path) == 0 {
		return Node{}, false
	}
	for i := 0; i < t.Len(); {
		entry := t.data.nodes[i]
		if t.data.view.Text()[entry.start:entry.headerEnd] != path[entry.depth] {
			i = entry.after
			continue
		}
		if entry.depth == len(path)-1 {
			return Node{data: t.data, pos: i}, true
		}
		i++
	}
	return Node{}, false
}

// Format prints only the statement count.
func (t Tree) Format(f fmt.State, _ rune) {
	_, _ = fmt.Fprintf(f, "config.Tree{nodes: %d}", t.Len())
}

// LogValue returns the statement count without source text.
func (t Tree) LogValue() slog.Value {
	return slog.GroupValue(slog.Int("nodes", t.Len()))
}

// index is shared by value handles, so even replacing an entire Tree cannot
// invalidate nodes already handed to a caller.
type index struct {
	view  parser.View
	nodes []entry
}

// entry describes one statement and the boundaries of its subtree. Children
// occupy [i+1, after). The next sibling, if any, starts at after.
type entry struct {
	start, headerEnd, end int
	closeStart, extent    int
	parent, depth, after  int
}

// appendNode doubles storage up to the validated item budget. Growing a
// large slice of entries in small increments repeatedly copies the index.
// Reserve only on demand, as even a million-line literal is a single node.
func (x *index) appendNode(e entry, limit int) {
	if n := len(x.nodes); n == cap(x.nodes) {
		next := make([]entry, n, n+min(max(n, 8), limit-n))
		copy(next, x.nodes)
		x.nodes = next
	}
	x.nodes = append(x.nodes, e)
}

func (x *index) fragment(start, end int) parser.Fragment {
	f, _ := x.view.Fragment(start, end)
	return f
}

func (x *index) walk(first, after int, descend bool) iter.Seq[Node] {
	return func(yield func(Node) bool) {
		for i := first; i < after; {
			if !yield(Node{data: x, pos: i}) {
				return
			}
			if descend {
				i++
			} else {
				i = x.nodes[i].after
			}
		}
	}
}
