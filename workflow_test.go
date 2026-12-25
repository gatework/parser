package parser_test

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/gatework/parser"
	"github.com/gatework/parser/config"
	"github.com/gatework/parser/field"
	"github.com/gatework/parser/table"
	"github.com/gatework/parser/terminal"
)

// A second pass enumerates only the unrecognized commands. Coverage.Remaining
// also retains whitespace, comments and punctuation for a lossless fallback.
func ExampleCoverage_IsMarked() {
	ctx := context.Background()
	content, err := parser.New(ctx, "a { b; c; }", parser.Limits{})
	if err != nil {
		fmt.Println(err)
		return
	}
	view := content.View()
	tree, _, err := config.Parse(ctx, view, config.Grammar{
		Braces: true, Options: parser.Options{Strict: true},
	})
	if err != nil {
		fmt.Println(err)
		return
	}
	marks := view.Coverage()
	for n := range tree.Walk() {
		command := n.Statement()
		switch command.Header().Text() {
		case "a", "b":
			if err := marks.Mark(command.Fragment()); err != nil {
				fmt.Println(err)
				return
			}
		}
	}
	for n := range tree.Walk() {
		f := n.Statement().Fragment()
		known, err := marks.IsMarked(f)
		if err != nil {
			fmt.Println(err)
			return
		}
		if !known {
			for span := range f.Spans() {
				fmt.Printf("line %d [%d,%d) %q\n", span.LineNumber(), span.StartByte(), span.EndByte(), span.Text())
			}
		}
	}
	// Output: line 1 [7,9) "c;"
}

func TestWorkflow_Config(t *testing.T) {
	t.Parallel()
	const raw = "show\r\na { b; \x1b[31mc\x1b[0m; }\r\nbroken { last;\r\n>\r\n"
	c := newContent(t, raw)
	cur := c.Cursor()
	v, clean, err := terminal.Clean(t.Context(), c, terminal.Rules{
		Echo:   func(s string) bool { return s == "show" },
		Prompt: func(s string) bool { return s == ">" },
	})
	if err != nil || !clean.Complete() {
		t.Fatal(err)
	}
	g := config.Grammar{Braces: true}
	tree, r, err := config.Parse(t.Context(), v, g)
	if err != nil || tree.Len() != 3 || len(r.Diagnostics()) != 1 {
		t.Fatalf("tree = %v, issues %v, error %v", tree, r.Diagnostics(), err)
	}
	d := r.Diagnostics()[0]
	if d.Line != 3 || d.At.Text() != "broken {" || d.Code != config.CodeUnclosedBlock {
		t.Fatal("diagnostic lost the physical line")
	}
	known, ok := tree.Find("a", "b")
	if !ok {
		t.Fatal("missing recognized statement")
	}
	marks := v.Coverage()
	if err := marks.Mark(known.Statement().Fragment()); err != nil {
		t.Fatal(err)
	}
	unknown, ok := tree.Find("a", "c")
	if !ok {
		t.Fatal("missing unknown statement")
	}
	f := unknown.Statement().Fragment()
	if marked, err := marks.IsMarked(f); err != nil || marked || f.StartByte() != 7 || f.EndByte() != 9 || f.Text() != "c;" {
		t.Fatal("sibling mark swallowed unknown statement")
	}
	spans := slices.Collect(f.Spans())
	if len(spans) != 2 || spans[0].Text() != "c" || spans[0].StartByte() != strings.Index(raw, "c\x1b") || spans[1].Text() != ";" || spans[1].LineNumber() != 2 {
		t.Fatal("lost disjoint raw ranges")
	}
	tokens, split, err := field.Split(t.Context(), unknown.Statement().Header(), field.Lexicon{})
	if err != nil || !split.Complete() || len(tokens) != 1 || tokens[0].Value() != "c" || tokens[0].Source().LineNumber() != 2 {
		t.Fatal("field provenance")
	}
	g.Options.Strict = true
	strict, issues, err := config.Parse(t.Context(), v, g)
	if !errors.Is(err, parser.ErrIncomplete) || strict != nil || !slices.Equal(issues.Diagnostics(), r.Diagnostics()) {
		t.Fatal("inconsistent strict diagnostics")
	}
	if cur.Position() != 0 || cur.UnparsedText() != raw || cur.UnparsedCount() != 4 {
		t.Fatal("a derived result changed line marks or the archive")
	}
}

func TestWorkflow_Table(t *testing.T) {
	t.Parallel()
	const raw = "show\nPort  Description\n1     up\x1b[32mlink\x1b[m\n--More--\b\b\b\b\b\b\b\b  \r\nPort    Description\n        west\n2       dmz\n\nPort  Description\n3     lan\n#"
	c := newContent(t, raw)
	v, clean, err := terminal.Clean(t.Context(), c, terminal.Rules{
		Echo:   func(s string) bool { return s == "show" },
		Prompt: func(s string) bool { return s == "#" },
		Pager:  regexp.MustCompile("--More--"),
	})
	if err != nil || !clean.Complete() {
		t.Fatal(err)
	}
	tables, r, err := table.Parse(t.Context(), v, table.Schema{
		Headers:      [][]string{{"Port", "Description"}},
		Continuation: func(f parser.Fragment) (int, bool) { return 1, strings.HasPrefix(f.Text(), "        ") },
	})
	if err != nil || !r.Complete() || len(tables) != 2 || tables[0].Len() != 2 || tables[1].Len() != 1 {
		t.Fatalf("tables %v, issues %v, error %v", tables, r.Diagnostics(), err)
	}
	rows := slices.Collect(tables[0].Rows())
	cell, ok := rows[0].Cell(1)
	if !ok || cell.Text() != "uplink west" {
		t.Fatal("continuation did not cross a page")
	}
	parts := slices.Collect(cell.Parts())
	if len(parts) != 2 || parts[0].LineNumber() != 3 || parts[1].LineNumber() != 6 || len(slices.Collect(parts[0].Spans())) != 2 {
		t.Fatal("cell and raw source disagree")
	}
	if c.Text() != raw || c.Cursor().UnparsedText() != raw {
		t.Fatal("archive changed")
	}
}
