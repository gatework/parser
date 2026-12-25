package field_test

import (
	"context"
	"fmt"

	"github.com/gatework/parser"
	"github.com/gatework/parser/field"
)

func ExampleSplit() {
	ctx := context.Background()
	c, err := parser.New(ctx, "set name 'edge west' tag \"\" path a\\ b", parser.Limits{})
	if err != nil {
		fmt.Println(err)
		return
	}
	for line := range c.View().All() {
		args, report, err := field.Split(ctx, line, field.Lexicon{Escape: '\\'})
		if err != nil || !report.Complete() {
			fmt.Println(err, report.Diagnostics())
			return
		}
		for _, arg := range args {
			fmt.Printf("%d %q\n", arg.Source().StartByte(), arg.Value())
		}
	}
	// Output:
	// 0 "set"
	// 4 "name"
	// 9 "edge west"
	// 21 "tag"
	// 25 ""
	// 28 "path"
	// 33 "a b"
}

func ExampleParse() {
	ctx := context.Background()
	labels, err := field.Compile(map[string][]string{"name": {"Device Name", "Node"}})
	if err != nil {
		fmt.Println(err)
		return
	}
	c, err := parser.New(ctx, "Device Name: edge-a\nNote: west\n  campus\nNode: edge-b\nNote:\n", parser.Limits{})
	if err != nil {
		fmt.Println(err)
		return
	}
	records, report, err := field.Parse(ctx, c.View(), field.Rules{Labels: labels, Start: "name"})
	if err != nil || !report.Complete() {
		fmt.Println(err, report.Diagnostics())
		return
	}
	for _, r := range records {
		for e := range r.Entries() {
			fmt.Printf("%d %s=%q\n", e.Label().LineNumber(), e.Name(), e.Value())
		}
	}
	// Output:
	// 1 name="edge-a"
	// 2 Note="west campus"
	// 4 name="edge-b"
	// 5 Note=""
}
