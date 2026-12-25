package field_test

import (
	"strings"
	"testing"

	"github.com/gatework/parser/field"
)

func BenchmarkSplit(b *testing.B) {
	line := fragment(b, "set description \"east edge\" 'blue' one\\ two ''\n")
	lex := field.Lexicon{Escape: '\\'}
	b.ReportAllocs()
	b.SetBytes(int64(len(line.Text())))
	for b.Loop() {
		args, report, err := field.Split(b.Context(), line, lex)
		if err != nil || !report.Complete() || len(args) != 6 || args[4].Value() != "one two" {
			b.Fatal("unexpected argument list")
		}
	}
}

func BenchmarkParse(b *testing.B) {
	v := source(b, strings.Repeat("Device Name: edge\r\nNote: first\n  second\nAddress: 2001:db8::1\n", 1000))
	labels, err := field.Compile(map[string][]string{"name": {"Device Name"}})
	if err != nil {
		b.Fatal(err)
	}
	rules := field.Rules{Labels: labels, Start: "name"}
	b.ReportAllocs()
	b.SetBytes(int64(v.Len()))
	for b.Loop() {
		records, report, err := field.Parse(b.Context(), v, rules)
		if err != nil || !report.Complete() || len(records) != 1000 {
			b.Fatal("unexpected records")
		}
	}
}
