package config

import (
	"context"
	"strings"

	"github.com/gatework/parser"
)

const (
	// CodeUnclosedBlock identifies an opening keyword or brace without a closer.
	CodeUnclosedBlock parser.Code = "config.unclosed_block"
	// CodeUnexpectedClose identifies a closer with no matching open block.
	CodeUnexpectedClose parser.Code = "config.unexpected_close"
	// CodeMismatchedClose identifies a closer crossing another open block.
	CodeMismatchedClose parser.Code = "config.mismatched_close"
	// CodeUnclosedOpaque identifies a literal block without a closing line.
	CodeUnclosedOpaque parser.Code = "config.unclosed_opaque"
	// CodeUnclosedQuote identifies a quoted string continuing past EOF.
	CodeUnclosedQuote parser.Code = "config.unclosed_quote"
	// CodeTrailingEscape identifies an escape with no following content.
	CodeTrailingEscape parser.Code = "config.trailing_escape"
	// CodeMissingHeader identifies an opening brace without a command.
	CodeMissingHeader parser.Code = "config.missing_header"
	// CodeMissingTerminator identifies a command missing its final semicolon.
	CodeMissingTerminator parser.Code = "config.missing_terminator"
)

// Parse groups statements in a view without marking any bytes. It takes a
// linear scan plus keyword lookups and caller predicates. The explicit stack
// is bounded by MaxDepth. Options.MaxItems bounds indexed statements,
// including entries later discarded during recovery.
//
// Malformed commands and unclosed explicit subtrees are omitted and diagnosed.
// Strict mode returns a nil tree and parser.ErrIncomplete for any diagnostic.
// Invalid rules, cancellation and exceeded limits always return a nil tree.
func Parse(ctx context.Context, view parser.View, grammar Grammar) (*Tree, parser.Report, error) {
	if err := ctx.Err(); err != nil {
		return nil, parser.Report{}, err
	}
	keys, err := compile(ctx, grammar)
	if err != nil {
		return nil, parser.Report{}, err
	}
	if grammar.MaxDepth == 0 {
		grammar.MaxDepth = DefaultMaxDepth
	}
	if grammar.Options.MaxItems == 0 {
		grammar.Options.MaxItems = parser.DefaultMaxItems
	}
	b := builder{grammar: grammar, keys: keys, data: &index{view: view}}
	for line := range view.All() {
		if err := ctx.Err(); err != nil {
			return nil, b.report, err
		}
		if err := b.readLine(ctx, line); err != nil {
			return nil, b.report, err
		}
	}
	if err := b.finish(); err != nil {
		return nil, b.report, err
	}
	if err := ctx.Err(); err != nil {
		return nil, b.report, err
	}
	if err := b.report.Err(grammar.Options); err != nil {
		return nil, b.report, err
	}
	return &Tree{data: b.data}, b.report, nil
}

// frame is an open scope. An empty closer indicates an indentation scope.
type frame struct {
	node, indent int
	closer       string
}

type builder struct {
	grammar      Grammar
	keys         keywords
	report       parser.Report
	data         *index
	stack        []frame
	items        int
	pending      command
	quote        byte
	quoteAt      int
	escaped      bool
	opaqueEnd    func(parser.Fragment) bool
	discardDepth int
}

func (b *builder) add(code parser.Code, at parser.Fragment) error {
	return b.report.Add(b.grammar.Options, code, at)
}

func (b *builder) checkDepth(depth int) error {
	if depth > b.grammar.MaxDepth {
		return &parser.LimitError{Resource: parser.ResourceDepth, Limit: b.grammar.MaxDepth, Observed: depth}
	}
	return nil
}

// push publishes one preorder entry. Its parent's extent is extended only
// once the child is known to be complete, so discarding a malformed subtree
// requires a single truncation.
func (b *builder) push(c command, end int, closer string, opaque bool) error {
	if b.grammar.Indent {
		for len(b.stack) > 0 {
			top := b.stack[len(b.stack)-1]
			if top.closer != "" || top.indent < c.indent {
				break
			}
			b.pop(0, 0)
		}
	}
	if err := b.checkDepth(len(b.stack) + 1); err != nil {
		return err
	}
	b.items++
	if err := b.grammar.Options.CheckItems(b.items); err != nil {
		return err
	}
	parent := -1
	if len(b.stack) > 0 {
		parent = b.stack[len(b.stack)-1].node
	}
	i := len(b.data.nodes)
	b.data.appendNode(entry{
		start: c.start, headerEnd: c.end, end: end, extent: end,
		parent: parent, depth: len(b.stack), after: i + 1,
	}, b.grammar.Options.MaxItems)
	if closer != "" || b.grammar.Indent && !opaque {
		b.stack = append(b.stack, frame{node: i, indent: c.indent, closer: closer})
		if closer != "" && !b.grammar.Braces {
			b.keys.close[closer]++
		}
	} else if parent >= 0 {
		b.data.nodes[parent].extent = end
	}
	return nil
}

func (b *builder) takeTop() frame {
	last := len(b.stack) - 1
	f := b.stack[last]
	b.stack = b.stack[:last]
	if f.closer != "" && !b.grammar.Braces {
		b.keys.close[f.closer]--
	}
	return f
}

func (b *builder) pop(start, end int) {
	e := &b.data.nodes[b.takeTop().node]
	e.after = len(b.data.nodes)
	if end != 0 {
		e.closeStart = start
		e.extent = end
	}
	if e.parent >= 0 {
		b.data.nodes[e.parent].extent = e.extent
	}
}

// closeBlock resynchronizes at a known ancestor. An empty closer signals
// the end of the current section or file.
func (b *builder) closeBlock(closer string, at parser.Fragment) error {
	if closer != "" && len(b.stack) == 0 {
		return b.add(CodeUnexpectedClose, at)
	}
	for len(b.stack) > 0 {
		top := b.stack[len(b.stack)-1]
		if top.closer == "" {
			b.pop(0, 0)
			continue
		}
		if top.closer == closer {
			b.pop(at.StartByte(), at.EndByte())
			return nil
		}
		code, where := CodeMismatchedClose, at
		if closer == "" {
			e := b.data.nodes[top.node]
			code, where = CodeUnclosedBlock, b.data.fragment(e.start, e.end)
		}
		if err := b.add(code, where); err != nil {
			return err
		}
		b.takeTop()
		b.data.nodes = b.data.nodes[:top.node]
	}
	return nil
}

func (b *builder) reset() error {
	b.discardDepth = 0
	return b.closeBlock("", parser.Fragment{})
}

func (b *builder) lineCommand() error {
	c := b.pending
	b.pending = command{}
	if len(b.keys.open) == 0 {
		return b.push(c, c.end, "", false)
	}
	at := b.data.fragment(c.start, c.end)
	text := at.Text()
	if active, known := b.keys.close[text]; known {
		if active == 0 {
			return b.add(CodeUnexpectedClose, at)
		}
		return b.closeBlock(text, at)
	}
	if i := strings.IndexAny(text, " \t\r\n"); i >= 0 {
		text = text[:i]
	}
	return b.push(c, c.end, b.keys.open[text], false)
}
