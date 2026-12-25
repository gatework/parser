package config_test

import (
	"strings"
	"testing"

	"github.com/gatework/parser"
	"github.com/gatework/parser/config"
)

func BenchmarkParse(b *testing.B) {
	const repeats = 1024
	for _, tc := range []struct {
		name, text string
		g          config.Grammar
		nodes      int
	}{
		{"flat", "add port\nset desc uplink\nset tag 10\n", config.Grammar{}, 3},
		{"indent", "port 1\n desc uplink\n tag 10\n", config.Grammar{Indent: true}, 3},
		{"pairs", "config ports\nedit 1\nset tag 10\nnext\nend\n", config.Grammar{Pairs: pairs()}, 3},
		{"braces", "ports { port 1 { tag 10; } }\n", config.Grammar{Braces: true}, 3},
	} {
		b.Run(tc.name, func(b *testing.B) {
			view := source(b, strings.Repeat(tc.text, repeats))
			b.SetBytes(int64(view.Len()))
			b.ReportAllocs()
			for b.Loop() {
				tree, report, err := config.Parse(b.Context(), view, tc.g)
				if err != nil || !report.Complete() || tree.Len() != repeats*tc.nodes {
					b.Fatal(tree, report.Diagnostics(), err)
				}
			}
		})
	}
}

func BenchmarkTreeWalk(b *testing.B) {
	view := source(b, strings.Repeat("ports { port 1 { tag 10; } }\n", 1024))
	tree, report, err := config.Parse(b.Context(), view, config.Grammar{Braces: true})
	if err != nil || !report.Complete() {
		b.Fatal(report.Diagnostics(), err)
	}
	b.ReportAllocs()
	for b.Loop() {
		count := 0
		for node := range tree.Walk() {
			if node.Statement().Header().Text() == "tag 10" {
				count++
			}
		}
		if count != 1024 {
			b.Fatal("invalid traversal")
		}
	}
}

// BenchmarkParseLarge measures the structural index separately from ingestion.
// Each pair of lines is an interface and its indented description.
func BenchmarkParseLarge(b *testing.B) {
	for _, tc := range []struct {
		name        string
		size, lines int
	}{
		{"default", 16 << 20, 200_000}, {"large", 64 << 20, 1_000_000},
	} {
		b.Run(tc.name, func(b *testing.B) {
			var text strings.Builder
			text.Grow(tc.size)
			const header = "interface eth0\r\n"
			description := " description " + strings.Repeat("x", 160)
			pairs := tc.lines / 2
			for i := range pairs {
				width := tc.size / pairs
				if i < tc.size%pairs {
					width++
				}
				text.WriteString(header)
				text.WriteString(description[:width-len(header)-1])
				text.WriteByte('\n')
			}
			c, err := parser.New(b.Context(), text.String(), parser.Limits{MaxBytes: tc.size, MaxLines: tc.lines})
			if err != nil || c.Len() != tc.lines || len(c.Text()) != tc.size {
				b.Fatal("bad source", err)
			}
			b.SetBytes(int64(tc.size))
			b.ReportAllocs()
			for b.Loop() {
				tree, r, err := config.Parse(b.Context(), c.View(), config.Grammar{Indent: true})
				if err != nil || !r.Complete() || tree.Len() != tc.lines {
					b.Fatal("bad tree", err)
				}
			}
		})
	}
}
