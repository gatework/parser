package field_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/gatework/parser"
	"github.com/gatework/parser/field"
)

func TestSplitLabel(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, text, sep, label, value string
		ok                            bool
	}{
		{"IPv6", "  IP Address\t: 2001:db8::1  ", ":", "IP Address", "2001:db8::1", true},
		{"empty", "Field:\t ", ":", "Field", "", true},
		{"multi-byte", "a => c=>d", "=>", "a", "c=>d", true},
		{"missing", "a", ":", "", "", false},
		{"empty label", " \t : value", ":", "", "", false},
		{"empty separator", "label: value", "", "", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := fragment(t, tc.text)
			l, v, ok := field.SplitLabel(f, tc.sep)
			if ok != tc.ok || l.Text() != tc.label || v.Text() != tc.value {
				t.Fatalf("got %q %q %t", l.Text(), v.Text(), ok)
			}
			if ok && (l.EndByte() > v.StartByte() || v.EndByte() > len(tc.text)) {
				t.Fatal("invalid bounds")
			}
		})
	}
}

func TestCompile(t *testing.T) {
	t.Parallel()
	rules := map[string][]string{"name": {"AP name", "ap  name", "名称"}, "id": {"Identifier", "\xff"}}
	tab, err := field.Compile(rules)
	if err != nil {
		t.Fatal(err)
	}
	rules["name"][0] = "other"
	delete(rules, "id")
	for _, tc := range []struct{ label, name string }{
		{"\tAp  NaME ", "name"}, {"名称", "name"}, {"NAME", "name"}, {"identifier", "id"}, {"\xff", "id"},
		{"unknown", ""}, {"\xfe", ""}, {"other", ""},
	} {
		t.Run(tc.label, func(t *testing.T) {
			t.Parallel()
			if name, ok := tab.Lookup(tc.label); name != tc.name || ok != (tc.name != "") {
				t.Fatalf("got %q %t", name, ok)
			}
		})
	}
	var zero field.LabelTable
	if _, ok := zero.Lookup("a"); ok {
		t.Fatal("zero table recognized a label")
	}
}

func TestCompileConflicts(t *testing.T) {
	t.Parallel()
	for range 20 {
		_, err := field.Compile(map[string][]string{"z": {"secret1"}, "b": {"SECret1", "secret2"}, "a": {"secret1", "Secret2"}})
		conflict, ok := errors.AsType[*field.ConflictError](err)
		if !ok || !errors.Is(err, parser.ErrInvalidRules) || conflict.Names() != [2]string{"a", "b"} || conflict.Alias() != "SECret1" {
			t.Fatalf("non-deterministic conflict %v", err)
		}
		if strings.Contains(strings.ToLower(err.Error()), "secret") {
			t.Fatal("error disclosed rule text")
		}
	}
	for _, invalid := range []map[string][]string{{"": {}}, {"a": {" \t "}}, {"a": {"x\ny"}}} {
		if _, err := field.Compile(invalid); !errors.Is(err, parser.ErrInvalidRules) {
			t.Fatalf("invalid table accepted: %v", err)
		}
	}
}
