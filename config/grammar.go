package config

import (
	"context"
	"fmt"
	"strings"

	"github.com/gatework/parser"
)

// DefaultMaxDepth limits nesting to 64 levels, counting roots as one level.
const DefaultMaxDepth = 64

// Pair opens a block with a first word and closes it with a whole command.
// Both keywords are single, case-sensitive words. Several pairs may share
// the same closer.
type Pair struct {
	Open, Close string
}

// Grammar selects the syntax of one input. The zero value reads flat,
// line-oriented commands. Blank lines are ignored between statements.
// Single and double quotes may span lines. Inside quotes only a matching
// unescaped quote closes the string.
//
// At a statement boundary callbacks see the visible line including indentation
// and trailing space, without its terminator. They run synchronously in the
// order Reset, Skip, Opaque. A match stops classification. The tree retains
// neither the callbacks nor the grammar.
type Grammar struct {
	Options parser.Options
	// MaxDepth counts levels including roots. Zero selects DefaultMaxDepth.
	MaxDepth int
	// Escape quotes the next byte, or continues at a line break. Zero disables it.
	Escape byte
	// Indent nests a command under the nearest preceding less-indented
	// command in its scope. Spaces and tabs each count as one byte.
	Indent bool
	// Pairs creates explicit scopes whose opening keywords override indentation.
	Pairs []Pair
	// Braces enables semicolon-terminated statements and brace-delimited
	// blocks. In this mode line breaks are whitespace. Indent and Pairs
	// must be disabled.
	Braces bool
	// Reset excludes a separator and returns to the top level.
	Reset func(line parser.Fragment) bool
	// Skip excludes a comment or another whole line without changing scope.
	Skip func(line parser.Fragment) bool
	// Opaque returns an end predicate for a literal block, or nil for an
	// ordinary command. The predicate sees every subsequent line, including
	// blank lines, until it matches. No other syntax is interpreted inside.
	Opaque func(header parser.Fragment) func(line parser.Fragment) bool
}

func (g Grammar) validate() error {
	if err := g.Options.Validate(); err != nil {
		return err
	}
	if g.MaxDepth < 0 {
		return fmt.Errorf("%w: negative max depth", parser.ErrInvalidLimits)
	}
	if g.Braces && (g.Indent || len(g.Pairs) != 0) {
		return fmt.Errorf("%w: brace mode excludes indentation and keyword pairs", parser.ErrInvalidRules)
	}
	if g.Escape != 0 && (strings.IndexByte(" \t\r\n'\"", g.Escape) >= 0 || g.Braces && strings.IndexByte("{};", g.Escape) >= 0) {
		return fmt.Errorf("%w: ambiguous escape byte", parser.ErrInvalidRules)
	}
	return nil
}

// keywords contains validated opening words and closing commands.
type keywords struct {
	open map[string]string
	// The value counts active openers for this closer. It lets us reject
	// repeated stray closers without rescanning the stack.
	close map[string]int
}

func compile(ctx context.Context, g Grammar) (keywords, error) {
	if err := g.validate(); err != nil {
		return keywords{}, err
	}
	if len(g.Pairs) == 0 {
		return keywords{}, nil
	}
	k := keywords{open: make(map[string]string), close: make(map[string]int)}
	for _, pair := range g.Pairs {
		if err := ctx.Err(); err != nil {
			return keywords{}, err
		}
		if !keyword(pair.Open, g.Escape) || !keyword(pair.Close, g.Escape) {
			return keywords{}, fmt.Errorf("%w: invalid block keyword", parser.ErrInvalidRules)
		}
		_, isCloser := k.close[pair.Open]
		if pair.Open == pair.Close || k.open[pair.Open] != "" || k.open[pair.Close] != "" || isCloser {
			return keywords{}, fmt.Errorf("%w: ambiguous block keyword", parser.ErrInvalidRules)
		}
		k.open[pair.Open] = pair.Close
		k.close[pair.Close] = 0
	}
	return k, nil
}

func keyword(s string, escape byte) bool {
	return s != "" && !strings.ContainsAny(s, " \t\r\n'\"") && (escape == 0 || strings.IndexByte(s, escape) < 0)
}
