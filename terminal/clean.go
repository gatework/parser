package terminal

import (
	"context"
	"regexp"
	"strings"

	"github.com/gatework/parser"
)

const (
	// CodeColor identifies ANSI SGR sequences.
	CodeColor parser.Code = "terminal.color"
	// CodeNUL identifies removed NUL bytes.
	CodeNUL parser.Code = "terminal.nul"
	// CodeErasure includes a backspace and the text it erased.
	CodeErasure parser.Code = "terminal.erasure"
	// CodeEcho identifies the leading command echo.
	CodeEcho parser.Code = "terminal.echo"
	// CodePrompt identifies the closing prompt.
	CodePrompt parser.Code = "terminal.prompt"
	// CodePager identifies a pagination marker.
	CodePager parser.Code = "terminal.pager"
	// CodeUnsupported flags a control sequence left intact.
	CodeUnsupported parser.Code = "terminal.unsupported_control"
)

// Rules selects optional noise filters. Zero rules remove only SGR colors
// and apply backspaces. Callbacks see trimmed visible text, synchronously.
type Rules struct {
	Options  parser.Options
	StripNUL bool
	// Echo is consulted only for the first nonblank line.
	Echo func(text string) bool
	// Prompt is consulted only for the last nonblank line.
	Prompt func(text string) bool
	// Pager matches nonempty markers inside line bodies. A marker-only
	// line is removed with its ending, even if the device backspaced over
	// the marker. Other matches remove only the marker.
	Pager *regexp.Regexp
}

// Clean returns a view over content with reasons for every exclusion.
// Backspace removes one preceding UTF-8 rune (or one invalid byte) on the
// same line. Unknown escape sequences produce diagnostics and remain visible.
// Every hard error and incomplete strict parse returns a zero View.
func Clean(ctx context.Context, content parser.Content, r Rules) (parser.View, parser.Report, error) {
	var report parser.Report
	if err := ctx.Err(); err != nil {
		return parser.View{}, report, err
	}
	if err := r.Options.Validate(); err != nil {
		return parser.View{}, report, err
	}
	if r.Pager != nil && r.Pager.MatchString("") {
		return parser.View{}, report, parser.ErrInvalidRules
	}
	controls := edits{source: content, options: r.Options}
	for line := range content.All() {
		if err := controls.scan(ctx, line, r.StripNUL, &report); err != nil {
			return parser.View{}, report, err
		}
	}
	view, err := content.Exclude(ctx, controls.list, r.Options)
	if err != nil {
		return parser.View{}, report, err
	}
	if r.Echo != nil || r.Prompt != nil || r.Pager != nil {
		view, err = r.filter(ctx, view, controls.list)
		if err != nil {
			return parser.View{}, report, err
		}
	}
	if err := ctx.Err(); err != nil {
		return parser.View{}, report, err
	}
	if err := report.Err(r.Options); err != nil {
		return parser.View{}, report, err
	}
	return view, report, nil
}

// edges applies whole-line predicates after controls have been removed.
// The same line cannot be both the echo and the prompt.
func (r Rules) edges(ctx context.Context, v parser.View) (echo, prompt parser.Fragment, err error) {
	if r.Echo == nil && r.Prompt == nil {
		return echo, prompt, nil
	}
	var first, last parser.Fragment
	for line := range v.All() {
		if err := ctx.Err(); err != nil {
			return echo, prompt, err
		}
		if strings.TrimSpace(line.Text()) == "" {
			continue
		}
		if first == (parser.Fragment{}) {
			first = line
		}
		last = line
	}
	if first.Text() != "" && r.Echo != nil && r.Echo(strings.TrimSpace(first.Text())) {
		echo = first
	}
	if err := ctx.Err(); err != nil {
		return echo, prompt, err
	}
	if last != echo && r.Prompt != nil && r.Prompt(strings.TrimSpace(last.Text())) {
		prompt = last
	}
	return echo, prompt, ctx.Err()
}

func (r Rules) filter(ctx context.Context, v parser.View, controls []parser.Exclusion) (parser.View, error) {
	echo, prompt, err := r.edges(ctx, v)
	if err != nil {
		return parser.View{}, err
	}
	noise := edits{source: v.Content(), options: r.Options}
	for line := range v.All() {
		if err := ctx.Err(); err != nil {
			return parser.View{}, err
		}
		switch {
		case line == echo:
			err = noise.hide(withEnding(line), CodeEcho)
		case line == prompt:
			err = noise.hide(withEnding(line), CodePrompt)
		case r.Pager != nil:
			err = noise.pages(line, r.Pager)
		}
		if err != nil {
			return parser.View{}, err
		}
	}
	if len(noise.list) == 0 {
		return v, nil
	}
	if err := r.Options.CheckItems(len(controls) + len(noise.list)); err != nil {
		return parser.View{}, err
	}
	return v.Content().Exclude(ctx, merge(controls, noise.list), r.Options)
}

// withEnding extends a visible line across exactly its terminator.
func withEnding(body parser.Fragment) parser.Fragment {
	v := body.View()
	end := body.EndByte()
	text := v.Text()
	if end < len(text) && text[end] == '\r' {
		end++
	}
	if end < len(text) && text[end] == '\n' {
		end++
	}
	full, _ := v.Fragment(body.StartByte(), end)
	return full
}

// merge combines ordered disjoint lists without a sort. Noise comes only
// from visible spans and therefore never overlaps the first pass.
func merge(a, b []parser.Exclusion) []parser.Exclusion {
	if len(a) == 0 {
		return b
	}
	out := make([]parser.Exclusion, 0, len(a)+len(b))
	for len(a) > 0 && len(b) > 0 {
		if a[0].Span.StartByte() < b[0].Span.StartByte() {
			out = append(out, a[0])
			a = a[1:]
		} else {
			out = append(out, b[0])
			b = b[1:]
		}
	}
	out = append(out, a...)
	return append(out, b...)
}
