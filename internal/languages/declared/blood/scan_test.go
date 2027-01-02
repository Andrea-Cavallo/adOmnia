package blood

import (
	"os"
	"strings"
	"testing"
)

func scanned(t *testing.T, text string) map[string]definition {
	t.Helper()
	found := map[string]definition{}
	for _, item := range readSource(text).definitions() {
		found[item.Name] = item
	}
	return found
}

func TestScanReadsTheLanguageReferenceExample(t *testing.T) {
	text := `namespace shop.cart

/// A line item.
pub struct Line {
    /// Stock code.
    pub sku: str
    qty: u64 = 1 << 2, priv raw: Map<str, Vec<u64>>
}

@derive(Copy, Eq)
pub enum Status {
    Open
    /// Settled.
    Paid { at: u64 }
}

const MAX_LINES: u64 = 100

priv fn add(a: u64, mut b: Map<str, u64>) -> u64 { a + b }

/// First line.
///
/// Second line.
@inline
pub fn Line.total<T: std.Ord>(l: Line,
    move f: (T) -> u64) -> Result<(), T> // note
    needs { std.sys.Fs } fails { TooBig }
    requires l.qty >= 1 {
    l.qty * 3
}
`
	got := scanned(t, text)
	line := got["shop.cart.Line"]
	if line.Kind != "struct" || line.Doc != "A line item." || line.Signature != "struct Line" || line.Line != 3 || line.EndLine != 7 || line.Namespace != "shop.cart" {
		t.Errorf("Line = %+v", line)
	}
	want := []member{{Name: "sku", Type: "str", Signature: "sku: str", Doc: "Stock code."}, {Name: "qty", Type: "u64", Signature: "qty: u64"},
		{Name: "raw", Type: "Map<str, Vec<u64>>", Signature: "raw: Map<str, Vec<u64>>", Private: true}}
	if len(line.Members) != 3 || line.Members[0] != want[0] || line.Members[1] != want[1] || line.Members[2] != want[2] {
		t.Errorf("fields = %+v", line.Members)
	}
	status := got["shop.cart.Status"]
	if status.Line != 9 || status.EndLine != 14 || len(status.Members) != 2 || status.Members[1].Signature != "Paid { at: u64 }" || status.Members[1].Doc != "Settled." {
		t.Errorf("Status = %+v", status)
	}
	if limit := got["shop.cart.MAX_LINES"]; limit.Type != "u64" || limit.Signature != "const MAX_LINES: u64" {
		t.Errorf("MAX_LINES = %+v", limit)
	}
	add := got["shop.cart.add"]
	if !add.Private || len(add.Parameters) != 2 || add.Parameters[1] != (parameter{"b", "Map<str, u64>"}) || add.Type != "u64" || add.Line != add.EndLine {
		t.Errorf("add = %+v", add)
	}
	total := got["shop.cart.Line.total"]
	signature := "fn Line.total<T: std.Ord>(l: Line, move f: (T) -> u64) -> Result<(), T> needs { std.sys.Fs } fails { TooBig } requires l.qty >= 1"
	if total.Signature != signature || total.Doc != "First line.\n\nSecond line." || total.Type != "Result<(), T>" {
		t.Errorf("total = %+v", total)
	}
	if total.Line != 23 || total.EndLine != 29 {
		t.Errorf("total lines = %d-%d", total.Line, total.EndLine)
	}
}

func TestScanQualifiesNamesAndOperations(t *testing.T) {
	text := `namespace std;
pub fn std.text.len(s: str) -> u64 = @intrinsic("str_len");
pub shareable service std.sys.Net default std.sys.Net.Live {
    fn socket(kind: u8) -> u64 fails { std.sys.IoError };
    /// Closes it.
    fn close(move fd: u64)
    priv fn hidden()
    fn addrs() -> Vec<u8> { [] }
}
pub layer std.sys.Net.Live: std.sys.Net needs { A } { fn socket(kind: u8) -> u64 { 0 } }
pub fn std.r#test.temp() {}
namespace other
trait T<A> { fn t(a: A) -> A }
impl<A> T<A> for Line { fn t(a: A) -> A { a } }
test "a title" { assert true }
`
	got := scanned(t, text)
	for name, signature := range map[string]string{
		"std.text.len":      "fn std.text.len(s: str) -> u64",
		"std.sys.Net":       "service std.sys.Net default std.sys.Net.Live",
		"std.sys.Net.addrs": "fn addrs() -> Vec<u8>",
		"std.sys.Net.Live":  "layer std.sys.Net.Live: std.sys.Net needs { A }",
		"std.test.temp":     "fn std.r#test.temp()",
		"other.T.t":         "fn t(a: A) -> A",
	} {
		if got[name].Signature != signature {
			t.Errorf("%s = %q", name, got[name].Signature)
		}
	}
	if closes := got["std.sys.Net.close"]; closes.Doc != "Closes it." || closes.Line != 5 || closes.EndLine != 5 {
		t.Errorf("close = %+v", closes)
	}
	if !got["std.sys.Net.hidden"].Private {
		t.Error("a private operation is public")
	}
	if got["a title"].Kind != "test" || got["<A> T<A> for Line"].Kind != "impl" {
		t.Errorf("test or impl missing: %+v", got)
	}
}

func TestScanKeepsStringsAndCommentsApart(t *testing.T) {
	text := "fn a() {\n  // fn no() {\n  let s = \"fn \\\" { ${b.c(\"x }\")} $$ $d\" + r#\"}\"{\"#\n  let c = '\"'; let d = '\\''; let e = '{'\n}\nfn b() {\n  let t = \"\"\"\n    \" { ${e}\n    \"\"\"\n  let multi = \"one\n } two\"\n}\nfn c() {}\n"
	s := readSource(text)
	if len(s.code) != len(text) || strings.Count(string(s.code), "\n") != strings.Count(text, "\n") {
		t.Fatal("the masked code moved")
	}
	if strings.Count(string(s.code), "{") != 3 || strings.Count(string(s.code), "}") != 3 {
		t.Errorf("code = %s", s.code)
	}
	for _, want := range []string{"b.c(", "${e}"} {
		if at := strings.Index(text, want); s.inLiteral(at + strings.IndexAny(want, "be") + 1) {
			t.Errorf("%s is code", want)
		}
	}
	for _, want := range []string{"no()", "x }", "$d", "one\n", " two"} {
		if !s.inLiteral(strings.Index(text, want) + 1) {
			t.Errorf("%q is in a string or a comment", want)
		}
	}
	names := []string{}
	for _, item := range s.definitions() {
		names = append(names, item.Name)
	}
	if strings.Join(names, " ") != "a b c" {
		t.Errorf("names = %v", names)
	}
}

func TestInLiteralAtTheEdges(t *testing.T) {
	for text, want := range map[string]bool{`"abc|`: true, `"abc"|`: false, `|"abc"`: false, `"|"`: true, `// note|`: true, "// note\n|": false,
		`"hi ${|}"`: false, `"hi ${na|me}"`: false, `"hi ${name}|"`: true, `"hi ${name|"` + "\nfn x() {}": false, `r"a|"`: true, `b"a|"`: true, `'a'|`: false} {
		at := strings.Index(text, "|")
		if got := readSource(strings.Replace(text, "|", "", 1)).inLiteral(at); got != want {
			t.Errorf("%s = %v", text, got)
		}
	}
}

// A missing brace, quote or name hides nothing outside the item that is being typed.
func TestScanSurvivesHalfWrittenFiles(t *testing.T) {
	for _, broken := range []string{"fn broken(a: u64, b: Ve", "fn broken() { if x { \"open", "fn", "pub struct", "struct S { a: u64, b", "enum E { A, B {",
		"fn a() { let s = \"${x.", "fn a() { r#\"never closed", "fn a() {\n  \"\"\"\n  text", "@derive(Eq", "fn Line.", "trait T { fn", "impl", "const X: Map<", "namespace ", "'", "service S { fn a() ->"} {
		got := scanned(t, "namespace p\nfn first() {}\n"+broken+"\nfn last() {}\n")
		if got["p.first"].Kind != "fn" || got["p.last"].Kind != "fn" && broken != "@derive(Eq" {
			t.Errorf("%q: %+v", broken, got)
		}
	}
}

// Every prefix of a real file, and the file with one byte missing, is read without a panic.
func TestScanNeverPanicsOnARealFile(t *testing.T) {
	content, err := os.ReadFile("testdata/tour.blood")
	if err != nil {
		t.Fatal(err)
	}
	text := string(content)
	for cut := range len(text) {
		readSource(text[:cut]).definitions()
		readSource(text[:cut] + text[cut+1:]).definitions()
	}
	got := scanned(t, text)
	if got["tour.Pair"].Members[1].Name != "right" || got["tour.Shape"].Members[1].Signature != "Rect { w: u64, h: u64 }" || got["tour.checked"].Type != "u64" {
		t.Errorf("definitions = %+v", got)
	}
	if first := got["tour.Duo"]; first.Doc == "" || first.Signature != "struct Duo<T>" {
		t.Errorf("Duo = %+v", first)
	}
}
