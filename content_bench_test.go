package parser_test

import (
	"strings"
	"testing"

	"github.com/gatework/parser"
)

var benchmarkTotal int

func benchmarkSource(name string) string {
	switch name {
	case "small":
		return strings.Repeat("key=value      \n", 64)
	case "short_lines":
		return strings.Repeat("set option value\n", 200_000)
	case "long_line":
		return strings.Repeat("x", parser.DefaultMaxBytes-2) + "\r\n"
	default:
		panic("unknown benchmark source")
	}
}

func BenchmarkNew(b *testing.B) {
	for _, name := range []string{"small", "short_lines", "long_line"} {
		b.Run(name, func(b *testing.B) {
			source := benchmarkSource(name)
			b.SetBytes(int64(len(source)))
			b.ReportAllocs()
			for b.Loop() {
				content, err := parser.New(b.Context(), source, parser.Limits{})
				if err != nil || content == (parser.Content{}) {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkRead(b *testing.B) {
	for _, name := range []string{"small", "short_lines", "long_line"} {
		b.Run(name, func(b *testing.B) {
			source := benchmarkSource(name)
			reader := strings.NewReader(source)
			b.SetBytes(int64(len(source)))
			b.ReportAllocs()
			for b.Loop() {
				reader.Reset(source)
				content, err := parser.Read(b.Context(), reader, parser.Limits{})
				if err != nil || content == (parser.Content{}) {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkLines(b *testing.B) {
	for _, name := range []string{"small", "short_lines", "long_line"} {
		b.Run(name, func(b *testing.B) {
			content, err := parser.New(b.Context(), benchmarkSource(name), parser.Limits{})
			if err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			for b.Loop() {
				total := 0
				for _, line := range content.Lines() {
					total += len(line.Text())
				}
				benchmarkTotal = total
			}
		})
	}
}

func BenchmarkAll(b *testing.B) {
	for _, name := range []string{"small", "short_lines", "long_line"} {
		b.Run(name, func(b *testing.B) {
			content, err := parser.New(b.Context(), benchmarkSource(name), parser.Limits{})
			if err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			for b.Loop() {
				total := 0
				for line := range content.All() {
					total += len(line.Text())
				}
				benchmarkTotal = total
			}
		})
	}
}

// BenchmarkIngestion exercises the two target sizes with exact byte and line limits.
func BenchmarkIngestion(b *testing.B) {
	for _, tc := range []struct {
		name        string
		size, lines int
	}{
		{"default", 16 << 20, 200_000},
		{"large", 64 << 20, 1_000_000},
	} {
		b.Run(tc.name, func(b *testing.B) {
			var buf strings.Builder
			buf.Grow(tc.size)
			prefix := "  description " + strings.Repeat("x", 128)
			for i := range tc.lines {
				n := tc.size / tc.lines
				if i < tc.size%tc.lines {
					n++
				}
				ending := "\n"
				if i%2 == 0 {
					ending = "\r\n"
				}
				buf.WriteString(prefix[:n-len(ending)])
				buf.WriteString(ending)
			}
			source := buf.String()
			limits := parser.Limits{MaxBytes: tc.size, MaxLines: tc.lines}
			b.Run("New", func(b *testing.B) {
				b.SetBytes(int64(tc.size))
				b.ReportAllocs()
				for b.Loop() {
					c, err := parser.New(b.Context(), source, limits)
					if err != nil || c.Len() != tc.lines {
						b.Fatal(err)
					}
				}
			})
			b.Run("Read", func(b *testing.B) {
				reader := strings.NewReader(source)
				b.SetBytes(int64(tc.size))
				b.ReportAllocs()
				for b.Loop() {
					reader.Reset(source)
					c, err := parser.Read(b.Context(), reader, limits)
					if err != nil || c.Len() != tc.lines {
						b.Fatal(err)
					}
				}
			})
		})
	}
}
