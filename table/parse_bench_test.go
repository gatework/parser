package table_test

import (
	"strings"
	"testing"

	"github.com/gatework/parser/table"
)

func BenchmarkParse(b *testing.B) {
	const count = 4096
	for _, tc := range []struct {
		name   string
		source string
		schema table.Schema
	}{
		{
			"fixed",
			"Port  Link  Description\n" + strings.Repeat("E1    up    uplink 1\n", count),
			table.Schema{Headers: [][]string{{"Port", "Link", "Description"}}},
		},
		{
			"whitespace",
			strings.Repeat("E1 up uplink 1\n", count),
			table.Schema{Fields: 3},
		},
		{
			"pages",
			strings.Repeat("Port  Link  Description\n"+strings.Repeat("E1    up    uplink\n            one\n", 32), count/32),
			table.Schema{Headers: [][]string{{"Port", "Link", "Description"}}, Continuation: continued},
		},
	} {
		b.Run(tc.name, func(b *testing.B) {
			v := view(b, tc.source)
			b.SetBytes(int64(len(tc.source)))
			b.ReportAllocs()
			for b.Loop() {
				tables, report, err := table.Parse(b.Context(), v, tc.schema)
				if err != nil || !report.Complete() || len(tables) != 1 || tables[0].Len() != count {
					b.Fatalf("table assembly failed: %v", err)
				}
			}
		})
	}
}
