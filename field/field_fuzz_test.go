package field_test

import (
	"strings"
	"testing"

	"github.com/gatework/parser"
	"github.com/gatework/parser/field"
)

func FuzzField(f *testing.F) {
	for _, seed := range []string{"", "a b\tx", "x''y \"a b\"", "a'", "one\\ two", "z\\", "a\n'\r'b", "\xff\x00", "\n\r\n", "Label: a:b\n  c\rValue:\nstray", "x: y\n  1\n  2"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, text string) {
		if len(text) > 4096 {
			t.Skip()
		}
		const escape = '\\'
		lex := field.Lexicon{Escape: escape}
		// Quoting arbitrary input as a single argument must preserve every byte.
		quoted := "'" + strings.NewReplacer("\\", "\\\\", "'", "\\'").Replace(text) + "'"
		tokens, report, err := field.Split(t.Context(), fragment(t, quoted), lex)
		if err != nil || !report.Complete() || len(tokens) != 1 || tokens[0].Value() != text || tokens[0].Source().Text() != quoted {
			t.Fatal("lossy quoted argument")
		}
		input := fragment(t, text)
		tokens, report, err = field.Split(t.Context(), input, lex)
		if err != nil {
			t.Fatal(err)
		}
		end := 0
		for _, tok := range tokens {
			s := tok.Source()
			if s.View() != input.View() || s.StartByte() < end || s.EndByte() <= s.StartByte() || strings.Trim(text[end:s.StartByte()], " \t\r\n") != "" {
				t.Fatal("token boundaries lost bytes")
			}
			// Returned tokens must split independently without diagnostics.
			again, check, err := field.Split(t.Context(), s, lex)
			if err != nil || !check.Complete() || len(again) != 1 || again[0].Value() != tok.Value() {
				t.Fatal("inconsistent argument")
			}
			end = s.EndByte()
		}
		for _, d := range report.Diagnostics() {
			if d.At.StartByte() < end || strings.Trim(text[end:d.At.StartByte()], " \t\r\n") != "" || d.At.EndByte() != len(text) {
				t.Fatal("invalid failure range")
			}
			end = d.At.EndByte()
		}
		if strings.Trim(text[end:], " \t\r\n") != "" {
			t.Fatal("lost final argument")
		}
		rules := field.Rules{Options: parser.Options{MaxDiagnostics: len(text) + 1}}
		records, report, err := field.Parse(t.Context(), input.View(), rules)
		if err != nil {
			t.Fatal(err)
		}
		// Every nonblank physical line must be owned by exactly one entry
		// or one diagnostic.
		lines := map[int]parser.Fragment{}
		for line := range input.View().All() {
			if strings.Trim(line.Text(), " \t") != "" {
				lines[line.LineNumber()] = line
			}
		}
		check := func(line parser.Fragment) {
			if want, ok := lines[line.LineNumber()]; !ok || want != line {
				t.Fatal("unexpected or duplicate line")
			}
			delete(lines, line.LineNumber())
		}
		for _, r := range records {
			for e := range r.Entries() {
				if e.Name() == "" {
					t.Fatal("empty label")
				}
				for line := range e.Lines() {
					check(line)
				}
			}
		}
		for _, d := range report.Diagnostics() {
			check(d.At)
		}
		if len(lines) != 0 {
			t.Fatal("lost record lines")
		}
	})
}
