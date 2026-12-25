package field_test

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"testing"

	"github.com/gatework/parser"
	"github.com/gatework/parser/field"
)

func TestParse(t *testing.T) {
	t.Parallel()
	v := source(t, " AP  Name : sw1\r\nAddress: 2001:db8::1\rAddress: 192.0.2.1\nNote:  first\n---\n  second\n  third\t \nEmpty:\nA name: sw2\nOther: more\n\nX: 1\n===\nX: 2")
	labels, err := field.Compile(map[string][]string{"name": {"AP Name", "A Name"}})
	if err != nil {
		t.Fatal(err)
	}
	rules := field.Rules{
		Labels:   labels,
		Start:    "name",
		Skip:     func(line parser.Fragment) bool { return line.Text() == "---" },
		Boundary: func(line parser.Fragment) bool { return line.Text() == "===" },
	}
	records, report, err := field.Parse(t.Context(), v, rules)
	if err != nil || !report.Complete() || len(records) != 4 {
		t.Fatalf("records %v diagnostics %v err %v", records, report.Diagnostics(), err)
	}
	entries := slices.Collect(records[0].Entries())
	want := []struct{ name, value string }{{"name", "sw1"}, {"Address", "2001:db8::1"}, {"Address", "192.0.2.1"}, {"Note", "first second third"}, {"Empty", ""}}
	if len(entries) != len(want) {
		t.Fatalf("entries %v", entries)
	}
	for i, e := range entries {
		if e.Name() != want[i].name || e.Value() != want[i].value {
			t.Fatalf("entry %d name %q value %q", i, e.Name(), e.Value())
		}
	}
	if entries[0].Label().Text() != "AP  Name" || entries[0].Label().StartByte() != 1 {
		t.Fatal("lost original label spelling or position")
	}
	if _, ok := records[0].Lookup("Missing"); ok {
		t.Fatal("found unknown name")
	}
	if e, ok := records[0].Lookup("Empty"); !ok || e.Value() != "" {
		t.Fatal("lost empty value")
	}
	if e, ok := records[0].Lookup("Address"); !ok || e.Value() != "2001:db8::1" {
		t.Fatal("lost first occurrence")
	}
	lines := slices.Collect(entries[3].Lines())
	parts := slices.Collect(entries[3].Parts())
	if len(lines) != 3 || len(parts) != 3 {
		t.Fatalf("lines %v parts %v", lines, parts)
	}
	for i, num := range []int{4, 6, 7} {
		if lines[i].LineNumber() != num || parts[i].LineNumber() != num || parts[i].View() != v || parts[i].Text() != []string{"first", "second", "third"}[i] {
			t.Fatalf("invalid fragment at index %d", i)
		}
	}
	if lines[2].Text() != "  third\t " {
		t.Fatal("line spelling changed")
	}
	for _, seq := range []func(func(parser.Fragment) bool){entries[3].Parts(), entries[3].Lines()} {
		for range seq {
			break
		}
	}
	for i, key := range []string{"name", "X", "X"} {
		if got, ok := records[i+1].Lookup(key); !ok || got.Value() != []string{"sw2", "1", "2"}[i] {
			t.Fatal("invalid record boundaries")
		}
	}
}

func TestParseContinuation(t *testing.T) {
	t.Parallel()
	v := source(t, "Servers =>\n   [2001:db8::1] => peer\n   backup\nNext => ok")
	rules := field.Rules{
		Separator: "=>",
		Continue:  func(line parser.Fragment) bool { return strings.HasPrefix(line.Text(), "  ") },
	}
	records, report, err := field.Parse(t.Context(), v, rules)
	if err != nil || !report.Complete() || len(records) != 1 {
		t.Fatalf("records %v err %v", records, err)
	}
	e, ok := records[0].Lookup("Servers")
	if !ok || e.Value() != "[2001:db8::1] => peer backup" || len(slices.Collect(e.Parts())) != 3 {
		t.Fatal("wrapped field changed")
	}
}

func TestParseIncomplete(t *testing.T) {
	t.Parallel()
	v := source(t, "  orphan\nA: 1\ninvalid\n  detached\nB: 2")
	for _, strict := range []bool{false, true} {
		records, report, err := field.Parse(t.Context(), v, field.Rules{Options: parser.Options{Strict: strict}})
		d := report.Diagnostics()
		if len(d) != 3 || d[0].Code != field.CodeOrphanContinuation || d[0].Line != 1 || d[1].Code != field.CodeUnmatchedLine || d[1].Line != 3 || d[2].Line != 4 || d[2].At.Text() != "  detached" {
			t.Fatalf("diagnostics %v", d)
		}
		if strict {
			if !errors.Is(err, parser.ErrIncomplete) || records != nil {
				t.Fatalf("strict got %v err %v", records, err)
			}
			continue
		}
		if err != nil || len(records) != 2 {
			t.Fatalf("partial got %v err %v", records, err)
		}
		if a, ok := records[0].Lookup("A"); !ok || a.Value() != "1" {
			t.Fatal("continuation attached across invalid line")
		}
		if b, ok := records[1].Lookup("B"); !ok || b.Value() != "2" {
			t.Fatal("did not resume")
		}
	}
}

func TestParseFailure(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, input string
		rules       field.Rules
		want        error
	}{
		{"separator", "a:b", field.Rules{Separator: "\n"}, parser.ErrInvalidRules},
		{"invalid limit", "", field.Rules{Options: parser.Options{MaxItems: -1}}, parser.ErrInvalidLimits},
		{"field count", "a:b\nc:d", field.Rules{Options: parser.Options{MaxItems: 1}}, parser.ErrLimit},
		{"continuation count", "a:b\n  c", field.Rules{Options: parser.Options{MaxItems: 1}}, parser.ErrLimit},
		{"diagnostic count", "a:b\nc\nd", field.Rules{Options: parser.Options{MaxDiagnostics: 1}}, parser.ErrLimit},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if records, _, err := field.Parse(t.Context(), source(t, tc.input), tc.rules); !errors.Is(err, tc.want) || records != nil {
				t.Fatalf("records %v err %v", records, err)
			}
		})
	}
	for _, input := range []string{"a:b", "a:b\nc:d"} {
		ctx, cancel := context.WithCancel(t.Context())
		rules := field.Rules{Skip: func(parser.Fragment) bool { cancel(); return false }}
		records, _, err := field.Parse(ctx, source(t, input), rules)
		cancel()
		if !errors.Is(err, context.Canceled) || records != nil {
			t.Fatalf("canceled got %v err %v", records, err)
		}
		if records, _, err := field.Parse(ctx, source(t, input), rules); !errors.Is(err, context.Canceled) || records != nil {
			t.Fatal("pre-canceled parsed")
		}
	}
}

func TestParseProvenance(t *testing.T) {
	t.Parallel()
	c, err := parser.New(t.Context(), "drop\nNote: one<gap>two\n", parser.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	a, _ := c.Bytes(0, 5)
	b, _ := c.Bytes(14, 19)
	v, err := c.Exclude(t.Context(), []parser.Exclusion{{Span: a, Reason: "header"}, {Span: b, Reason: "marker"}}, parser.Options{})
	if err != nil {
		t.Fatal(err)
	}
	records, report, err := field.Parse(t.Context(), v, field.Rules{})
	if err != nil || !report.Complete() || len(records) != 1 {
		t.Fatalf("records %v err %v", records, err)
	}
	e, ok := records[0].Lookup("Note")
	if !ok || e.Value() != "onetwo" {
		t.Fatalf("unexpected value %q", e.Value())
	}
	for part := range e.Parts() {
		spans := slices.Collect(part.Spans())
		if len(spans) != 2 || spans[0].LineNumber() != 2 || spans[0].Text() != "one" || spans[1].Text() != "two" {
			t.Fatalf("incorrect source %v", spans)
		}
	}
}

func TestNoSourceInLogs(t *testing.T) {
	t.Parallel()
	const marker = "sensitive-marker"
	v := source(t, "Name: "+marker)
	records, _, err := field.Parse(t.Context(), v, field.Rules{})
	if err != nil {
		t.Fatal(err)
	}
	e, _ := records[0].Lookup("Name")
	tokens, _, err := field.Split(t.Context(), fragment(t, marker), field.Lexicon{})
	if err != nil {
		t.Fatal(err)
	}
	aliases, _ := field.Compile(map[string][]string{"a": {marker}})
	_, conflict := field.Compile(map[string][]string{"a": {marker}, "b": {marker}})
	secretNames, _ := field.Compile(map[string][]string{marker: {"Name"}})
	private, _, err := field.Parse(t.Context(), v, field.Rules{Labels: secretNames})
	if err != nil {
		t.Fatal(err)
	}
	var entry field.Entry
	for item := range private[0].Entries() {
		entry = item
	}
	for _, x := range []any{aliases, conflict, e, tokens[0], records[0], tokens, records,
		struct{ table field.LabelTable }{aliases},
		struct{ err error }{conflict},
		struct{ record field.Record }{private[0]},
		struct{ entry field.Entry }{entry},
		struct{ token field.Token }{tokens[0]},
	} {
		var b strings.Builder
		fmt.Fprintf(&b, "%v %+v %#v %s %q", x, x, x, x, x)
		slog.New(slog.NewTextHandler(&b, nil)).InfoContext(t.Context(), "test", "value", x)
		slog.New(slog.NewJSONHandler(&b, nil)).InfoContext(t.Context(), "test", "value", x)
		if strings.Contains(b.String(), marker) {
			t.Errorf("source leaked for %T", x)
		}
	}
}
