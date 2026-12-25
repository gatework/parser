package field

import (
	"context"
	"fmt"
	"strings"

	"github.com/gatework/parser"
)

const (
	// CodeUnclosedQuote identifies a token with an unterminated quoted part.
	CodeUnclosedQuote parser.Code = "field.unclosed_quote"
	// CodeDanglingEscape identifies an escape without a following byte.
	CodeDanglingEscape parser.Code = "field.dangling_escape"
)

// Lexicon controls command argument splitting.
type Lexicon struct {
	Options parser.Options
	// Escape quotes the next byte literally inside or outside a quoted part.
	// Zero disables escapes. Quotes and separators cannot serve as escapes.
	Escape byte
}

// Token is one complete argument, possibly composed of adjacent quoted and
// unquoted parts. The zero value has no source.
type Token struct {
	source  parser.Fragment
	escape  byte
	quoted  bool
	escaped bool
}

// Source returns the spelling including quotes and escapes.
func (t Token) Source() parser.Fragment { return t.source }

// Quoted reports whether any part was quoted, including an empty quoted part.
func (t Token) Quoted() bool { return t.quoted }

// Value strips matched quotes and escape prefixes. A present empty argument
// has an empty value and a nonempty Source.
func (t Token) Value() string {
	s := t.source.Text()
	if !t.quoted && !t.escaped {
		return s
	}
	if !t.escaped && isQuote(s[0]) && s[len(s)-1] == s[0] && strings.IndexByte(s[1:len(s)-1], s[0]) < 0 {
		return s[1 : len(s)-1]
	}
	var out strings.Builder
	out.Grow(len(s))
	var quote byte
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case t.escape != 0 && c == t.escape:
			i++
			out.WriteByte(s[i])
		case quote != 0 && c == quote:
			quote = 0
		case quote == 0 && isQuote(c):
			quote = c
		default:
			out.WriteByte(c)
		}
	}
	return out.String()
}

// Format reports the source position without printing the argument.
func (t Token) Format(f fmt.State, _ rune) {
	_, _ = fmt.Fprintf(f, "field.Token{line: %d}", t.source.LineNumber())
}

// Split identifies arguments delimited by space, tab, CR or LF outside
// single and double quotes. Either kind of quote can start inside an argument.
// An incomplete final argument is diagnosed and excluded from the result.
// MaxItems bounds the number of returned tokens.
func Split(ctx context.Context, input parser.Fragment, lex Lexicon) ([]Token, parser.Report, error) {
	var report parser.Report
	if err := ctx.Err(); err != nil {
		return nil, report, err
	}
	if err := lex.Options.Validate(); err != nil {
		return nil, report, err
	}
	if isQuote(lex.Escape) || isSpace(lex.Escape) {
		return nil, report, fmt.Errorf("%w: invalid field escape", parser.ErrInvalidRules)
	}
	var tokens []Token
	s := input.Text()
	for i := 0; i < len(s); {
		if i%4096 == 0 {
			if err := ctx.Err(); err != nil {
				return nil, parser.Report{}, err
			}
		}
		if isSpace(s[i]) {
			i++
			continue
		}
		t, code, err := lex.scan(ctx, input, i)
		if err != nil {
			return nil, parser.Report{}, err
		}
		if code != "" {
			if err := report.Add(lex.Options, code, t.source); err != nil {
				return nil, parser.Report{}, err
			}
			break
		}
		if err := lex.Options.CheckItems(len(tokens) + 1); err != nil {
			return nil, parser.Report{}, err
		}
		tokens = append(tokens, t)
		i += len(t.source.Text())
	}
	if err := ctx.Err(); err != nil {
		return nil, parser.Report{}, err
	}
	if err := report.Err(lex.Options); err != nil {
		return nil, report, err
	}
	return tokens, report, nil
}

func (l Lexicon) scan(ctx context.Context, input parser.Fragment, start int) (Token, parser.Code, error) {
	s := input.Text()
	t := Token{escape: l.Escape}
	var quote byte
	i, check := start, start
	for ; i < len(s); i++ {
		if i >= check {
			check = i + 4096
			if err := ctx.Err(); err != nil {
				return Token{}, "", err
			}
		}
		c := s[i]
		if quote == 0 && isSpace(c) {
			break
		}
		switch {
		case l.Escape != 0 && c == l.Escape:
			t.escaped = true
			i++
			if i == len(s) {
				t.source, _ = input.Slice(start, i)
				return t, CodeDanglingEscape, nil
			}
		case quote != 0 && c == quote:
			quote = 0
		case quote == 0 && isQuote(c):
			t.quoted = true
			quote = c
		}
	}
	t.source, _ = input.Slice(start, i)
	if quote != 0 {
		return t, CodeUnclosedQuote, nil
	}
	return t, "", nil
}

func isQuote(b byte) bool {
	return b == '\'' || b == '"'
}

func isSpace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\r' || b == '\n'
}
