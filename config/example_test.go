package config_test

import (
	"context"
	"fmt"
	"strings"

	"github.com/gatework/parser"
	"github.com/gatework/parser/config"
)

func ExampleParse() {
	ctx := context.Background()
	content, err := parser.New(ctx, "group ports\n edit 1\n set state up\n next\nend", parser.Limits{})
	if err != nil {
		fmt.Println(err)
		return
	}
	tree, report, err := config.Parse(ctx, content.View(), config.Grammar{
		Pairs: []config.Pair{{Open: "group", Close: "end"}, {Open: "edit", Close: "next"}},
	})
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println(report.Complete())
	for node := range tree.Walk() {
		fmt.Println(node.Statement().Header().LineNumber(), strings.Join(node.Path(), " / "))
	}
	// Output:
	// true
	// 1 group ports
	// 2 group ports / edit 1
	// 3 group ports / edit 1 / set state up
}

func ExampleStatement_Fragment() {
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
	coverage := view.Coverage()
	b, ok := tree.Find("a", "b")
	if ok {
		if err := coverage.Mark(b.Statement().Fragment()); err != nil {
			fmt.Println(err)
			return
		}
	}
	for part := range coverage.Remaining() {
		fmt.Printf("%d %d %q\n", part.StartByte(), part.EndByte(), part.Text())
	}
	// Output:
	// 0 4 "a { "
	// 6 11 " c; }"
}
