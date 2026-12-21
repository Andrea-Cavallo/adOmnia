package toml

import (
	"testing"
)

func TestCovExtraUnquoteEscapes(t *testing.T) {
	cases := map[string]string{
		`plain`:                  "plain",
		`line\nbreak`:            "line\nbreak",
		`tab\there`:              "tab\there",
		`cr\rhere`:               "cr\rhere",
		`back\\slash`:            "back\\slash",
		`quote\"inside`:          `quote"inside`,
		`unknown\qescape`:        `unknown\qescape`,
		`trailing\`:              `trailing\`,
		`\n\t\r\\\"`:             "\n\t\r\\\"",
		`single 'quote' stays`:   "single 'quote' stays",
		`escape in middle \n ok`: "escape in middle \n ok",
	}
	for input, want := range cases {
		if got := unquote(input); got != want {
			t.Errorf("unquote(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestCovExtraMultilineAndEscapedStrings(t *testing.T) {
	doc := Parse([]byte(`
[strings]
basic = "hello \n world"
literal = 'raw \n stays'
single = """one line"""
multi = """line one
line two
line three"""
multisingle = '''first
second'''
inline = "a" trailing
unclosed = "never ends
num = 42
float = 3.14
date = 2024-01-02T03:04:05Z
bool = true
badbool = falsey
unquoted = bare
`))
	table := Table(doc, "strings")
	if table == nil {
		t.Fatal("strings table missing")
	}
	if got := String(table, "basic"); got != "hello \n world" {
		t.Fatalf("basic = %q", got)
	}
	if got := String(table, "literal"); got != "raw \n stays" {
		t.Fatalf("literal = %q", got)
	}
	if got := String(table, "single"); got != "one line" {
		t.Fatalf("single = %q", got)
	}
	if got := String(table, "multi"); got != "line one\nline two\nline three" {
		t.Fatalf("multi = %q", got)
	}
	if got := String(table, "multisingle"); got != "first\nsecond" {
		t.Fatalf("multisingle = %q", got)
	}
	if _, ok := table["inline"]; ok {
		t.Fatal("inline with trailing junk must be ignored")
	}
	if _, ok := table["unclosed"]; ok {
		t.Fatal("unclosed string must be ignored")
	}
	if got := String(table, "num"); got != "42" {
		t.Fatalf("num = %q", got)
	}
	if got := String(table, "float"); got != "3.14" {
		t.Fatalf("float = %q", got)
	}
	if got := String(table, "date"); got != "2024-01-02T03:04:05Z" {
		t.Fatalf("date = %q", got)
	}
	if value, ok := Value(table, "bool").(bool); !ok || !value {
		t.Fatalf("bool = %#v", Value(table, "bool"))
	}
	if _, ok := table["badbool"]; ok {
		t.Fatal("badbool must be ignored")
	}
	if _, ok := table["unquoted"]; ok {
		t.Fatal("unquoted must be ignored")
	}
}

func TestCovExtraUnterminatedMultilineAndArrays(t *testing.T) {
	doc := Parse([]byte(`
[arrays]
empty = []
multi = [
  "a",
  "b", # comment
]
broken = [1, 2
unterminated = """no end
`))
	table := Table(doc, "arrays")
	if table == nil {
		t.Fatal("arrays table missing")
	}
	if got, ok := Value(table, "empty").([]any); !ok || len(got) != 0 {
		t.Fatalf("empty = %#v", Value(table, "empty"))
	}
	if got, ok := Value(table, "multi").([]any); !ok || len(got) != 2 {
		t.Fatalf("multi = %#v", Value(table, "multi"))
	}
	if _, ok := table["broken"]; ok {
		t.Fatal("broken array must be dropped")
	}
	if _, ok := table["unterminated"]; ok {
		t.Fatal("unterminated multiline must be dropped")
	}
}

func TestCovExtraInlineTablesAndDottedKeys(t *testing.T) {
	doc := Parse([]byte(`
[tool]
"quoted.key" = "value"
inline = { a = 1, b = "two", nested.x = true, broken = }
bad = { noequals }
arr = [ { k = "v" } ]
[arrTable]
sub.key = "ok"
`))
	if got := String(doc, "tool", "quoted", "key"); got != "value" {
		t.Fatalf("quoted key = %q", got)
	}
	inline := Table(doc, "tool", "inline")
	if inline == nil || String(inline, "b") != "two" || String(inline, "a") != "1" {
		t.Fatalf("inline = %#v", inline)
	}
	if nested := Table(inline, "nested"); nested == nil || nested["x"] != true {
		t.Fatalf("nested inline = %#v", inline)
	}
	if bad, ok := Table(doc, "tool")["bad"].(map[string]any); !ok || len(bad) != 0 {
		t.Fatalf("an inline table with only unparseable entries becomes an empty table: %#v", Table(doc, "tool")["bad"])
	}
	if got, ok := Value(doc, "tool", "arr").([]any); !ok || len(got) != 1 {
		t.Fatalf("arr = %#v", Value(doc, "tool", "arr"))
	}
	if got := String(doc, "arrTable", "sub", "key"); got != "ok" {
		t.Fatalf("dotted path = %q", got)
	}
}

func TestCovExtraMalformedStructureAndAccessors(t *testing.T) {
	doc := Parse([]byte(`
[[incomplete]
[x
no end bracket
[]
[. ]
key =
= value
[ok]
value = "yes"
`))
	if got := String(doc, "ok", "value"); got != "yes" {
		t.Fatalf("ok.value = %q", got)
	}
	// Value on non-map and missing path.
	if Value(doc, "ok", "value", "deeper") != nil {
		t.Fatal("traversing into a string must return nil")
	}
	if Table(doc, "missing") != nil {
		t.Fatal("missing table must be nil")
	}
	if Strings(doc, "ok", "value") != nil {
		t.Fatal("Strings on a string must be nil")
	}
	if Strings(doc) != nil {
		t.Fatal("Strings on root map must be nil")
	}
	if Tables(doc, "ok") != nil {
		t.Fatal("Tables on a map must be nil")
	}
	// Strings filters non-string entries; Tables accepts []any of maps and ignores others.
	table := doc["ok"].(map[string]any)
	table["mixed"] = []any{"a", 3, "b"}
	table["mixedTables"] = []any{map[string]any{"k": "v"}, "no"}
	table["directTables"] = []map[string]any{{"k": "v"}}
	if got := Strings(doc, "ok", "mixed"); len(got) != 2 || got[0] != "a" || got[1] != "b" {
		t.Fatalf("mixed strings = %#v", got)
	}
	if got := Tables(doc, "ok", "mixedTables"); len(got) != 1 || String(got[0], "k") != "v" {
		t.Fatalf("mixed tables = %#v", got)
	}
	if got := Tables(doc, "ok", "directTables"); len(got) != 1 || String(got[0], "k") != "v" {
		t.Fatalf("direct tables = %#v", got)
	}
	// assign replaces a non-map value on the path.
	root := map[string]any{"a": "scalar"}
	assign(root, []string{"a", "b"}, "c")
	if child, ok := root["a"].(map[string]any); !ok || child["b"] != "c" {
		t.Fatalf("assign over scalar = %#v", root)
	}
	assign(root, nil, "ignored")
}

func TestCovExtraTableAtAndArrayTableNested(t *testing.T) {
	root := map[string]any{}
	first := arrayTable(root, []string{"a", "b", "items"})
	first["name"] = "one"
	second := arrayTable(root, []string{"a", "b", "items"})
	second["name"] = "two"
	items := Tables(root, "a", "b", "items")
	if len(items) != 2 || String(items[0], "name") != "one" || String(items[1], "name") != "two" {
		t.Fatalf("items = %#v", items)
	}
	// tableAt recreates over non-map.
	root["x"] = "scalar"
	tbl := tableAt(root, []string{"x", "y"})
	tbl["z"] = "ok"
	if got := String(root, "x", "y", "z"); got != "ok" {
		t.Fatalf("tableAt = %#v", root)
	}
}

func TestCovExtraParseValueEdgeCases(t *testing.T) {
	lines := []string{"a = 1"}
	idx := 0
	if _, _, ok := parseValue("", lines, &idx); ok {
		t.Fatal("empty raw must fail")
	}
	if _, _, ok := parseValue(`"esc\"aped"`, lines, &idx); !ok {
		t.Fatal("escaped quote string must parse")
	}
	if _, _, ok := parseValue("{ a = 1", lines, &idx); ok {
		t.Fatal("inline table without closing brace must fail")
	}
	if _, _, ok := parseValue(`"""abc`, []string{`"""start`, `"still no end`}, &idx); ok {
		t.Fatal("unterminated multiline must fail")
	}
	// Token followed by a comment: raw stays non-empty and is rejected by Parse.
	val, rest, ok := parseValue(`123 # comment`, lines, &idx)
	if !ok || val != "123" || rest == "" {
		t.Fatalf("number with comment = %#v %q %v", val, rest, ok)
	}
	if isNumber("") || isNumber("---") || isNumber("1x") {
		t.Fatal("invalid numbers accepted")
	}
	if !isNumber("a1.2") || !isNumber("2024-01-02") {
		t.Fatal("valid tokens rejected")
	}
}
