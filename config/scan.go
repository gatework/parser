package config

import (
	"context"
	"strings"

	"github.com/gatework/parser"
)

// command records the first and last meaningful byte of a header. An end
// offset of zero means that no command has started.
type command struct {
	start, end, indent int
}

func (b *builder) readLine(ctx context.Context, line parser.Fragment) error {
	if b.opaqueEnd != nil {
		if !b.opaqueEnd(line) {
			return nil
		}
		b.opaqueEnd = nil
		c := b.pending
		b.pending = command{}
		if b.discardDepth > 0 {
			return nil
		}
		return b.push(c, line.EndByte(), "", true)
	}
	if b.pending.end == 0 {
		if b.grammar.Reset != nil && b.grammar.Reset(line) {
			return b.reset()
		}
		if b.grammar.Skip != nil && b.grammar.Skip(line) {
			return nil
		}
		if b.grammar.Opaque != nil {
			text := line.Text()
			left := strings.TrimLeft(text, " \t")
			if left != "" {
				if end := b.grammar.Opaque(line); end != nil {
					indent := len(text) - len(left)
					b.pending = command{start: line.StartByte() + indent, end: line.StartByte() + len(strings.TrimRight(text, " \t")), indent: indent}
					b.opaqueEnd = end
					return nil
				}
			}
		}
	}
	return b.scan(ctx, line)
}

// scan examines each byte at most once. Escapes shield a single byte, and
// a final escape shields the physical line break. Whitespace outside quotes
// extends a command only when another token follows.
func (b *builder) scan(ctx context.Context, line parser.Fragment) error {
	if b.escaped {
		// Keep the escaped break even when the continuation is blank.
		b.pending.end = line.StartByte()
		b.escaped = false
	}
	text := line.Text()
	for i := 0; i < len(text); i++ {
		if i%(32<<10) == 0 {
			if err := ctx.Err(); err != nil {
				return err
			}
		}
		at := line.StartByte() + i
		ch := text[i]
		if !b.escaped && b.quote == 0 {
			if ch == ' ' || ch == '\t' {
				continue
			}
			if b.grammar.Braces && (ch == ';' || ch == '{' || ch == '}') {
				end := at + 1
				if ch == '}' && i+1 < len(text) && text[i+1] == ';' {
					end++
					i++
				}
				if err := b.delimiter(ch, at, end); err != nil {
					return err
				}
				continue
			}
		}
		b.consume(ch, at, i)
	}
	if b.grammar.Braces || b.pending.end == 0 || b.quote != 0 || b.escaped {
		return nil
	}
	return b.lineCommand()
}

func (b *builder) consume(ch byte, at, column int) {
	if b.pending.end == 0 {
		b.pending.start = at
		b.pending.indent = column
	}
	b.pending.end = at + 1
	switch {
	case b.escaped:
		b.escaped = false
	case b.grammar.Escape != 0 && ch == b.grammar.Escape:
		b.escaped = true
	case b.quote != 0:
		if ch == b.quote {
			b.quote = 0
		}
	case ch == '\'' || ch == '"':
		b.quote = ch
		b.quoteAt = at
	}
}

// delimiter runs only outside quotes. A malformed opening without a header
// suppresses its entire subtree to prevent children leaking into a parent.
func (b *builder) delimiter(ch byte, start, end int) error {
	c := b.pending
	b.pending = command{}
	if b.discardDepth > 0 {
		switch ch {
		case '{':
			b.discardDepth++
			return b.checkDepth(len(b.stack) + b.discardDepth)
		case '}':
			b.discardDepth--
		}
		return nil
	}
	switch ch {
	case '{':
		if c.end == 0 {
			b.discardDepth = 1
			if err := b.checkDepth(len(b.stack) + 1); err != nil {
				return err
			}
			return b.add(CodeMissingHeader, b.data.fragment(start, end))
		}
		return b.push(c, end, "}", false)
	case '}':
		if c.end != 0 {
			if err := b.add(CodeMissingTerminator, b.data.fragment(c.start, c.end)); err != nil {
				return err
			}
		}
		return b.closeBlock("}", b.data.fragment(start, end))
	default:
		if c.end == 0 {
			return nil
		}
		return b.push(c, end, "", false)
	}
}

func (b *builder) finish() error {
	c := b.pending
	if c.end != 0 {
		code, at := CodeMissingTerminator, b.data.fragment(c.start, c.end)
		switch {
		case b.opaqueEnd != nil:
			code = CodeUnclosedOpaque
		case b.quote != 0:
			code = CodeUnclosedQuote
			at = b.data.fragment(b.quoteAt, b.quoteAt+1)
		case b.escaped:
			code = CodeTrailingEscape
			at = b.data.fragment(c.end-1, c.end)
		}
		if err := b.add(code, at); err != nil {
			return err
		}
	}
	return b.reset()
}
