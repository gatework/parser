package terminal

import (
	"context"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/gatework/parser"
)

type edits struct {
	source  parser.Content
	options parser.Options
	list    []parser.Exclusion
}

func (e *edits) add(start, end int, code parser.Code) error {
	n := len(e.list)
	if n > 0 && e.list[n-1].Reason == code && e.list[n-1].Span.EndByte() == start {
		start = e.list[n-1].Span.StartByte()
		e.list = e.list[:n-1]
	}
	if err := e.options.CheckItems(len(e.list) + 1); err != nil {
		return err
	}
	s, ok := e.source.Bytes(start, end)
	if !ok {
		return parser.ErrSourceRange
	}
	e.list = append(e.list, parser.Exclusion{Span: s, Reason: code})
	return nil
}

func (e *edits) hide(f parser.Fragment, code parser.Code) error {
	for s := range f.Spans() {
		if err := e.add(s.StartByte(), s.EndByte(), code); err != nil {
			return err
		}
	}
	return nil
}

func (e *edits) pages(line parser.Fragment, re *regexp.Regexp) error {
	text := line.Text()
	limit := e.options.MaxItems
	if limit == 0 {
		limit = parser.DefaultMaxItems
	}
	matches := re.FindAllStringIndex(text, min(limit, len(text))+1)
	if len(matches) == 0 {
		return e.erasedPage(line, re)
	}
	if err := e.options.CheckItems(len(matches)); err != nil {
		return err
	}
	onlyMarker := true
	last := 0
	for _, m := range matches {
		if m[0] == m[1] {
			return parser.ErrInvalidRules
		}
		if strings.TrimSpace(text[last:m[0]]) != "" {
			onlyMarker = false
		}
		last = m[1]
	}
	if onlyMarker && strings.TrimSpace(text[last:]) == "" {
		return e.hide(withEnding(line), CodePager)
	}
	for _, m := range matches {
		part, _ := line.Slice(m[0], m[1])
		if err := e.hide(part, CodePager); err != nil {
			return err
		}
	}
	return nil
}

// Some devices backspace over their own pager before sending the next page.
// The control pass leaves a blank line that would end a table. Require both
// the original marker and an erasure, so real blank separators survive.
func (e *edits) erasedPage(line parser.Fragment, re *regexp.Regexp) error {
	if strings.TrimSpace(line.Text()) != "" {
		return nil
	}
	raw, ok := e.source.Line(line.LineNumber())
	if !ok || !strings.Contains(raw.Text(), "\b") {
		return nil
	}
	match := re.FindStringIndex(raw.Text())
	if match == nil {
		return nil
	}
	if match[0] == match[1] {
		return parser.ErrInvalidRules
	}
	return e.hide(withEnding(line), CodePager)
}

func (e *edits) scan(ctx context.Context, line parser.Line, stripNUL bool, report *parser.Report) error {
	base := line.Span().StartByte()
	text := line.Text()
	floor := base
	if err := ctx.Err(); err != nil {
		return err
	}
	for i := 0; i < len(text); {
		if i%(32<<10) == 0 {
			if err := ctx.Err(); err != nil {
				return err
			}
		}
		start := i
		b := text[i]
		i++
		var code parser.Code
		switch b {
		case 0:
			if !stripNUL {
				continue
			}
			code = CodeNUL
		case '\b':
			start = e.erase(floor, base+start) - base
			code = CodeErasure
		case '\x1b':
			end, color := escape(text, start)
			i = end
			if !color {
				floor = base + end
				f, _ := e.source.View().Fragment(base+start, base+end)
				if err := report.Add(e.options, CodeUnsupported, f); err != nil {
					return err
				}
				continue
			}
			code = CodeColor
		default:
			continue
		}
		if err := e.add(base+start, base+i, code); err != nil {
			return err
		}
	}
	return nil
}

// erase folds any trailing edits into this erasure. Each removed span
// is popped at most once, even for a long sequence of backspaces.
func (e *edits) erase(base, pos int) int {
	for len(e.list) > 0 {
		i := len(e.list) - 1
		s := e.list[i].Span
		if s.EndByte() != pos || s.StartByte() < base {
			break
		}
		pos = s.StartByte()
		e.list = e.list[:i]
	}
	_, size := utf8.DecodeLastRuneInString(e.source.Text()[base:pos])
	return pos - size
}

// escape recognizes only complete CSI ... m sequences with SGR parameters.
// Other escapes, including an unfinished control string, are kept literally.
func escape(text string, start int) (int, bool) {
	i := start + 1
	if i == len(text) {
		return i, false
	}
	switch text[i] {
	case '[':
		sgr := true
		for i++; i < len(text); i++ {
			c := text[i]
			if c >= '0' && c <= '9' || c == ';' || c == ':' {
				continue
			}
			if c >= 0x40 && c <= 0x7e {
				return i + 1, sgr && c == 'm'
			}
			if c < 0x20 || c > 0x3f {
				// Do not consume a new escape or a byte of a UTF-8 rune.
				return i, false
			}
			sgr = false
		}
	case ']', 'P', '^', '_', 'X':
		for i++; i < len(text); i++ {
			if text[i] == '\a' {
				return i + 1, false
			}
			if text[i] == '\x1b' && i+1 < len(text) && text[i+1] == '\\' {
				return i + 2, false
			}
		}
	default:
		return i + 1, false
	}
	return len(text), false
}
