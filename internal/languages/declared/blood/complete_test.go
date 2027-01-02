package blood

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/lsp"
)

// completionProject is a project with its own index, without the real toolchain of the machine.
type completionProject struct {
	t     *testing.T
	root  string
	index *index
}

func newCompletionProject(t *testing.T, files map[string]string) *completionProject {
	t.Helper()
	t.Setenv("PATH", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	t.Setenv("BLOOD_HOME", t.TempDir())
	t.Setenv("LOCALAPPDATA", t.TempDir())
	t.Setenv("BLOOD_PKG_CACHE", t.TempDir())
	root := t.TempDir()
	for name, content := range files {
		writeProjectFile(t, root, name, content)
	}
	p := &completionProject{t: t, root: root, index: newIndex(root)}
	p.index.rescan = 0
	return p
}

// installGuide puts a fake compiler on PATH with the .sig files next to it.
func (p *completionProject) installGuide(files map[string]string) {
	p.t.Helper()
	home := p.t.TempDir()
	name := "blood"
	if os.PathSeparator == '\\' {
		name = "blood.exe"
	}
	writeProjectFile(p.t, home, "bin/"+name, "")
	if err := os.Chmod(filepath.Join(home, "bin", name), 0o755); err != nil {
		p.t.Fatal(err)
	}
	for name, content := range files {
		writeProjectFile(p.t, home, "share/blood/skill/"+name, content)
	}
	p.t.Setenv("PATH", filepath.Join(home, "bin"))
}

func (p *completionProject) installStd() {
	p.t.Helper()
	content, err := os.ReadFile("testdata/std.sig")
	if err != nil {
		p.t.Fatal(err)
	}
	p.installGuide(map[string]string{"std.sig": string(content)})
}

// at completes at the | in text, as the unsaved content of file.
func (p *completionProject) at(file, text string, open map[string]string) []lsp.CompletionItem {
	p.t.Helper()
	before, after, ok := strings.Cut(text, "|")
	if !ok {
		p.t.Fatalf("no cursor in %q", text)
	}
	line := before[strings.LastIndexByte(before, '\n')+1:]
	path := filepath.Join(p.root, filepath.FromSlash(file))
	texts := map[string]string{path: before + after}
	for name, content := range open {
		texts[filepath.Join(p.root, filepath.FromSlash(name))] = content
	}
	return p.index.complete(p.t.Context(), lsp.CompletionRequest{Path: path, Text: before + after, OpenTexts: texts,
		Position: lsp.Position{Line: strings.Count(before, "\n"), Character: len(utf16.Encode([]rune(line)))}})
}

func labels(items []lsp.CompletionItem) []string {
	names := make([]string, len(items))
	for i, item := range items {
		names[i] = item.Label
	}
	return names
}

func find(items []lsp.CompletionItem, label string) *lsp.CompletionItem {
	if i := slices.IndexFunc(items, func(item lsp.CompletionItem) bool { return item.Label == label }); i >= 0 {
		return &items[i]
	}
	return nil
}

// want checks that the labels are offered and, after a leading "-", that they are not.
func want(t *testing.T, items []lsp.CompletionItem, names ...string) {
	t.Helper()
	for _, name := range names {
		label, absent := strings.CutPrefix(name, "-")
		if (find(items, label) != nil) == absent {
			t.Errorf("%s: got %v", name, labels(items))
		}
	}
}

func wantExactly(t *testing.T, items []lsp.CompletionItem, names ...string) {
	t.Helper()
	if got := labels(items); !slices.Equal(got, names) {
		t.Errorf("got %v, want %v", got, names)
	}
}

const cartSource = `namespace shop.cart

/// A line item.
pub struct Line {
    /// Stock code.
    pub sku: str
    priv raw: u64
    price: shop.money.Price
}

pub enum Status {
    Open
    /// Settled.
    Paid { at: u64 }
}

/// Adds two numbers.
pub fn add(a: u64, b: u64) -> u64 { a + b }
priv fn hidden_helper() {}
pub fn Line.new(sku: str) -> Line { Line { sku: sku.clone(), raw: 0, price: shop.money.zero() } }
pub fn Line.count() -> u64 { 0 }
pub fn Line.total(l: Line) -> u64 { l.raw }
priv fn Line.secret(l: Line) {}
pub const EMPTY: Line = Line { sku: "" }
`

func shopProject(t *testing.T) *completionProject {
	return newCompletionProject(t, map[string]string{
		"package.blood":     "Package { name: \"shop\" }\n",
		"src/cart.blood":    cartSource,
		"src/money.blood":   "namespace shop.money\npub struct Price { cents: u64 }\npub fn zero() -> Price { Price { cents: 0 } }\npub fn Price.show(p: Price) -> str { \"\" }\npriv fn mint() {}\n",
		"src/sibling.blood": "namespace shop.cart\npriv fn sibling_helper() {}\npub fn sibling() {}\n",
	})
}

func TestBareWordOffersWhatIsNearFirst(t *testing.T) {
	p := shopProject(t)
	p.installStd()
	items := p.at("src/cart.blood", cartSource+"pub fn work(amount: u64) {\n    let anchor: str = \"\"\n    a|\n}\n", nil)
	want(t, items, "amount", "anchor", "add", "assert", "-sibling", "-EMPTY")
	if first := labels(items)[:3]; !slices.Equal(first, []string{"amount", "anchor", "add"}) {
		t.Errorf("first = %v", first)
	}
	add := find(items, "add")
	if add.Detail != "fn add(a: u64, b: u64) -> u64" || string(add.Documentation) != `"Adds two numbers."` || add.Kind != kindFunction {
		t.Errorf("add = %+v", add)
	}
	// The host cuts a long list: what starts with the typed text comes before what only contains its letters.
	fuzzy := slices.IndexFunc(items, func(item lsp.CompletionItem) bool { return item.Label == "Malformed" })
	if exact := slices.IndexFunc(items, func(item lsp.CompletionItem) bool { return item.Label == "assert" }); fuzzy < exact {
		t.Errorf("assert is %d, Malformed is %d", exact, fuzzy)
	}
	all := p.at("src/cart.blood", cartSource+"fn work() {\n    |\n}\n", nil)
	want(t, all, "sibling", "sibling_helper", "hidden_helper", "Line", "Status", "EMPTY", "shop", "shop.money", "shop.money.zero", "std", "cli", "bind", "Vec", "Option", "match", "u64",
		"-shop.money.mint", "-Line.total", "-total", "-Price")
	if zero := find(all, "shop.money.zero"); zero != nil && zero.FilterText != "zero" {
		t.Errorf("zero = %+v", zero)
	}
	want(t, p.at("src/cart.blood", "namespace shop.cart\nfn f() {\n    zer|\n}\n", nil), "shop.money.zero")
}

func TestNothingInsideStringsAndCommentsOrWhileNaming(t *testing.T) {
	p := shopProject(t)
	for _, text := range []string{"fn f() { \"ad|\" }", "fn f() { // ad|\n}", "/// ad|", "fn f() { \"ad|", "fn ad|", "fn f() { let ad|", "struct Li|", "fn f() { let x = 1|", "@der|", "fn f() { \"$ad|\" }",
		"fn f() { r\"${ad|}\" }", "fn f() { 1.|", "fn f() { f().|", "fn f() { xs[0].|", "fn f() { \"\".|", "fn f() { match x { .|", "fn f() { self.|"} {
		if items := p.at("src/cart.blood", cartSource+text, nil); len(items) != 0 {
			t.Errorf("%q: %v", text, labels(items))
		}
	}
	want(t, p.at("src/cart.blood", cartSource+"fn f() { \"total ${ad|}\" }", nil), "add")
	want(t, p.at("src/cart.blood", cartSource+"fn f() { \"total ${ad|\n}\nfn g() {}\n", nil), "add")
	want(t, p.at("src/cart.blood", cartSource+"fn f() { for i in 0..ad|", nil), "add")
	if items := p.at("package.blood", "Package { na|", nil); items != nil {
		t.Errorf("manifest: %v", labels(items))
	}
}

func TestMembersOfNamespacesAndTypes(t *testing.T) {
	p := shopProject(t)
	p.installStd()
	in := func(expression string) []lsp.CompletionItem {
		return p.at("src/main.blood", "namespace shop\nfn f() { "+expression+" }\n", nil)
	}
	wantExactly(t, in("shop.|"), "f", "cart", "money")
	want(t, in("shop.cart.|"), "Line", "Status", "add", "sibling", "-hidden_helper", "-sibling_helper", "-shop")
	wantExactly(t, in("shop.cart.Line.|"), "count", "new", "total")
	wantExactly(t, in("shop.cart.Status.|"), "Open", "Paid")
	if paid := find(in("shop.cart.Status.P|"), "Paid"); paid.Detail != "Paid { at: u64 }" || string(paid.Documentation) != `"Settled."` || paid.Kind != kindEnumMember {
		t.Errorf("Paid = %+v", paid)
	}
	want(t, in("std.|"), "text", "sys", "Vec", "Option", "-std", "-rt")
	wantExactly(t, in("std.text.|"), "byte", "Chars", "join", "len", "push", "trim")
	want(t, in("std.sys.Stdio.|"), "eprintln", "write_out", "Live")
	wantExactly(t, in("Option.|"), "None", "Some", "is_some", "unwrap_or")
	want(t, in("Vec.|"), "new", "push")
	want(t, in("std.r#test.|"), "temp_name")
	if items := in("nowhere.|"); len(items) != 0 {
		t.Errorf("unknown namespace: %v", labels(items))
	}
}

func TestMembersOfAValueWhoseTypeIsWritten(t *testing.T) {
	p := shopProject(t)
	p.installStd()
	for expression, expected := range map[string][]string{
		"let l: Line = make()\n    l.|":                                              {"price", "raw", "sku", "secret", "total", "clone"},
		"let l: view Line = make()\n    l.|":                                         {"price", "raw", "sku", "secret", "total", "clone"},
		"let l = Line { sku: \"a\", raw: 1 }\n    l.|":                               {"price", "raw", "sku", "secret", "total", "clone"},
		"let l = Line.new(\"a\")\n    l.|":                                           {"price", "raw", "sku", "secret", "total", "clone"},
		"let l = shop.cart.Line.new(\"a\")\n    l.|":                                 {"price", "raw", "sku", "secret", "total", "clone"},
		"let l = Line {\n        raw: 1\n    }\n    l.p|":                            {"price"},
		"let l: Line = make()\n    l.price.|":                                        {"cents", "show", "clone"},
		"let l: Line = make()\n    l.price.cents.|":                                  {"to_u8"},
		"let v: Vec<u64> = []\n    v.|":                                              {"clone", "len", "push", "sort_by"},
		"let v = Vec.new<u64>()\n    v.|":                                            {"len", "push", "sort_by"},
		"let s: str = \"\"\n    s.|":                                                 {"byte", "clone", "len", "push", "trim"},
		"let b: [u8; 4] = b\"abcd\"\n    b.|":                                        {"clone", "find_byte", "len"},
		"let o: Option<str> = .None\n    o.|":                                        {"clone", "is_some", "unwrap_or"},
		"let e: std.sys.IoError = make()\n    e.|":                                   {"kind", "path", "message"},
		"let l: Line = make()\n    assert x is .Some(l)\n    l.to|":                  {"total"},
		"let l: Line = make()\n    match x {\n .A(l) if l.ok() => 1\n .B => l.to| }": {"total"},
		"let l: Line = make()\n    let n = if ok { 1 } else if l.to|":                {"total"},
		"EMPTY.s|": {"sku", "secret"},
		"for l: Line in lines() {\n        l.to|\n    }":  {"total"},
		"loop (l: Line = make()) {\n        l.to|\n    }": {"total"},
		"let n: u64 = 1; let l: Line = make(); l.to|":     {"total"},
		// The type is not written, or the name is another one by now.
		"let l: Line = make()\n    if x is .Some(l) &&\n ok { l.| }":           {},
		"let l: Line = make()\n    if x is .Some(l)\n && ok { l.| }":           {},
		"let l: Line = make()\n    if x is .Some(l)\n {\n l.| }":               {},
		"let l: Line = make()\n    while ok && x is .Some(l) && l.| { }":       {},
		"let l: Line = make()\n    match x { .A(l) if l.| }":                   {},
		"let l: Line = make()\n    match x {\n .B => 1\n .A(l) if ok && l.| }": {},
		"let l: Line = make()\n    match x {\n .A(l)\n if ok && l.| }":         {},
		"let l: Line = make()\n    match x {\n .A(l)\n if l.ok() => l.| }":     {},
		"let l: Line = make()\n    match x {\n .A(l) if l.ok() =>\n l.| }":     {},
		"let l = make()\n    l.|":                                              {},
		"let n = Line.count()\n    n.|":                                        {},
		"let l = Line.new(\"a\").total()\n    l.|":                             {},
		"let l = Line.new(\"a\")\n        .total()\n    l.|":                   {},
		"let l: Line = make()\n    xs.each { l => l.| }":                       {},
		"let l: Line = make()\n    for l in xs { l.| }":                        {},
		"let l: Line = make()\n    if x is .Some(l) { l.| }":                   {},
		"let l: Line = make()\n    match x { .Some(l) => l.| }":                {},
		"let l: Line = make()\n    let (l, m) = pair()\n    l.|":               {},
		"let l: Line = make()\n    let .Some(l) = x else { }\n    l.|":         {},
		"{ let l: Line = make() }\n    l.|":                                    {},
		"let l: (Line, Line) = make()\n    l.|":                                {},
		"let l: Line -> u64 = make()\n    l.|":                                 {},
		"let l: Missing = make()\n    l.|":                                     {},
	} {
		items := p.at("src/cart.blood", cartSource+"fn work() {\n    "+expression+"\n}\n", nil)
		if got := labels(items); !slices.Equal(got, expected) {
			t.Errorf("%s\n got %v, want %v", expression, got, expected)
		}
	}
	method := "namespace shop.cart\nfn f(move l: shop.cart.Line, n: u64) -> u64\n    needs { std.sys.Stdio }\n{\n    l.|\n}\n"
	want(t, p.at("src/main.blood", method, nil), "sku", "total", "raw", "-secret", "-count")
	// Another namespace sees no private field.
	want(t, p.at("src/main.blood", strings.Replace(method, "namespace shop.cart", "namespace shop", 1), nil), "sku", "total", "-raw", "-secret")
	operation := "namespace shop.cart\nimpl std.Show for Line {\n    fn other(a: str) {}\n    fn show(l: Line) -> str { l.| }\n}\n"
	want(t, p.at("src/main.blood", operation, nil), "sku", "total", "-len")
}

func TestColumnsAreUTF16(t *testing.T) {
	p := shopProject(t)
	items := p.at("src/cart.blood", cartSource+"fn work(l: Line) { print(\"è 🩸 è\"); l.sk| }\n", nil)
	wantExactly(t, items, "sku")
}

func TestPrivateNamesStayInTheirNamespace(t *testing.T) {
	p := shopProject(t)
	from := func(namespace string) []lsp.CompletionItem {
		return p.at("src/main.blood", "namespace "+namespace+"\nfn work() { helper| }\n", nil)
	}
	want(t, from("shop.cart"), "hidden_helper", "sibling_helper")
	if items := from("shop.money"); len(items) != 0 {
		t.Errorf("other namespace: %v", labels(items))
	}
	// With its path a private name is only for its own file.
	want(t, p.at("src/cart.blood", cartSource+"fn work() { shop.cart.| }\n", nil), "hidden_helper", "-sibling_helper")
}

func TestOpenFilesAndEditsOnDiskReplaceWhatWasRead(t *testing.T) {
	p := shopProject(t)
	ask := func(open map[string]string) []lsp.CompletionItem {
		return p.at("src/main.blood", "namespace shop\nfn f() { shop.money.| }\n", open)
	}
	wantExactly(t, ask(nil), "Price", "zero")
	unsaved := map[string]string{"src/money.blood": "namespace shop.money\nfn unsaved() {}\n", "src/new.blood": "namespace shop.money\nfn from_new_file() {}\n"}
	wantExactly(t, ask(unsaved), "from_new_file", "unsaved")
	wantExactly(t, ask(nil), "Price", "zero")
	writeProjectFile(t, p.root, "src/money.blood", "namespace shop.money\npub fn rewritten() {}\n")
	wantExactly(t, ask(nil), "rewritten")
	if err := os.Remove(filepath.Join(p.root, "src", "money.blood")); err != nil {
		t.Fatal(err)
	}
	if items := ask(nil); len(items) != 0 {
		t.Errorf("deleted file: %v", labels(items))
	}
}

// Only the files that changed are parsed again.
func TestIndexKeepsUnchangedFiles(t *testing.T) {
	p := shopProject(t)
	path := filepath.Join(p.root, "src", "main.blood")
	p.index.namesFor(t.Context(), path, nil)
	key := pathKey(filepath.Join(p.root, "src", "money.blood"))
	before := &p.index.parsed[key].definitions[0]
	p.index.namesFor(t.Context(), path, nil)
	if after := &p.index.parsed[key].definitions[0]; after != before {
		t.Error("an unchanged file was parsed again")
	}
}

func TestDependenciesOfThePackageOnly(t *testing.T) {
	hash := strings.Repeat("ab", 32)
	p := newCompletionProject(t, map[string]string{
		"app/package.blood":         "Package {\n    name: \"app\"\n    deps: [\n        Dep { name: \"mcp\" }\n        Dep { name: \"shared\" }\n        Dep { name: \"http\" }\n    ]\n}\n",
		"app/package.lock":          "Lock {\n  deps: [\n    LockedDep {\n      name: \"mcp\"\n      hash: \"blake3:" + hash + "\"\n    }\n  ]\n}\n",
		"libs/shared/package.blood": "Package { name: \"shared\" }\n",
		"libs/shared/a.blood":       "namespace shared\npub fn help() {}\npriv fn internal() {}\npub struct Box { priv raw: u64, size: u64 }\n",
		"libs/other/package.blood":  "Package { name: \"other\" }\n",
		"libs/other/a.blood":        "namespace other\npub fn unrelated() {}\n",
	})
	cache := os.Getenv("BLOOD_PKG_CACHE")
	writeProjectFile(t, cache, hash+"/package.blood", "Package { name: \"mcp\" }\n")
	writeProjectFile(t, cache, hash+"/mcp.blood", "namespace mcp\npub struct Server { name: str }\npriv fn secret() {}\n")
	writeProjectFile(t, cache, hash+"/mcp_tests.blood", "namespace mcp\nfn only_in_tests() {}\n")
	p.installGuide(map[string]string{"std.sig": "fn std.a()\n", "pkg.sig": "# header\nstruct http.Client { url: str, .. }\nfn http.get(url: str) -> http.Client\nfn httpx.no()\nfn zip.no(http: http.Client)\n"})
	in := func(expression string) []lsp.CompletionItem {
		return p.at("app/src/main.blood", "namespace app\nfn f() { "+expression+" }\n", nil)
	}
	want(t, in("|"), "mcp", "shared", "http", "std", "-other", "-zip", "-httpx")
	wantExactly(t, in("mcp.|"), "Server")
	wantExactly(t, in("shared.|"), "Box", "help")
	wantExactly(t, in("http.|"), "Client", "get")
	wantExactly(t, in("let c: http.Client = make(); c.|"), "url")
	wantExactly(t, in("let b: shared.Box = make(); b.|"), "size")
	ranks := func(label string) byte { return find(in("|"), label).SortText[0] }
	if order := []byte{ranks("f"), ranks("mcp"), ranks("std"), ranks("match")}; !slices.IsSorted(order) || order[0] == order[3] {
		t.Error("project, packages, std and keywords are not in this order")
	}
}

// Without the toolchain, or with a guide it does not understand, completion still knows the project.
func TestCompletionWithoutAUsableStd(t *testing.T) {
	for name, sig := range map[string]string{"missing": "", "garbage": "\x00\x01", "unknown": "hello\n{{{\nfn\n"} {
		p := shopProject(t)
		if sig != "" {
			p.installGuide(map[string]string{"std.sig": sig})
		}
		want(t, p.at("src/main.blood", "namespace shop\nfn f() { | }\n", nil), "shop", "std", "Vec", "match")
		if items := p.at("src/main.blood", "namespace shop\nfn f() { std.| }\n", nil); len(items) != 0 {
			t.Errorf("%s: %v", name, labels(items))
		}
	}
}

func TestSignatureLinesFollowTheGenerator(t *testing.T) {
	content, err := os.ReadFile("testdata/std.sig")
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]definition{}
	for _, item := range readSignatures(strings.ReplaceAll(string(content), "\n", "\r\n"), nil) {
		found[item.Name] = item
	}
	if item := found["std.text.byte"]; item.Signature != "fn std.text.byte(s: str, i: u64) -> u8" || item.Type != "u8" || len(item.Parameters) != 2 {
		t.Errorf("byte = %+v", item)
	}
	if item := found["std.sys.Stdio"]; item.Kind != "service" || item.Signature != "service std.sys.Stdio default std.sys.Stdio.Live" {
		t.Errorf("Stdio = %+v", item)
	}
	if item := found["std.Option"]; len(item.Members) != 2 || item.Members[1].Signature != "Some { value: T }" {
		t.Errorf("Option = %+v", item)
	}
	if item := found["std.Vec"]; item.Kind != "struct" || len(item.Members) != 0 {
		t.Errorf("Vec = %+v", item)
	}
	if item := found["std.text.Chars"]; len(item.Members) != 1 {
		t.Errorf("Chars = %+v", item)
	}
	if _, known := found["std.future.Thing"]; known {
		t.Error("an unknown line became a definition")
	}
}

func TestHalfWrittenFilesStillComplete(t *testing.T) {
	p := shopProject(t)
	for _, text := range []string{"fn f(l: Line) { if l.sku.is_empty() { l.|", "fn f(l: Line) {\n    l.|\n\npub fn next() {}\n", "fn f(l: Line) {\n  g(l.|\n}\n", "fn f(l: Line) { let s = \"${l.|",
		"fn broken(\n\nfn f(l: Line) { l.|"} {
		want(t, p.at("src/cart.blood", cartSource+text, nil), "sku", "total")
	}
	content, err := os.ReadFile("testdata/tour.blood")
	if err != nil {
		t.Fatal(err)
	}
	text := string(content)
	p.index.rescan = time.Hour
	for cut := 0; cut < len(text); cut += 7 {
		p.at("src/tour.blood", text[:cut]+"|"+text[min(len(text), cut+5):], nil)
	}
	want(t, p.at("src/tour.blood", text+"fn more(s: Shape, p: Point) { p.| }\n", nil), "x", "y")
	wantExactly(t, p.at("src/tour.blood", text+"fn more() { Shape.| }\n", nil), "Circle", "Empty", "Rect")
}

func TestCancelledCompletionStopsReading(t *testing.T) {
	p := shopProject(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if files := p.index.namesFor(ctx, filepath.Join(p.root, "src", "main.blood"), nil); files != nil {
		t.Errorf("files = %d", len(files))
	}
	want(t, p.at("src/main.blood", "namespace shop\nfn f() { shop.| }\n", nil), "cart")
}

// 4,000 files are the most that are read; the first answer has to come while the user still waits for it.
func TestCompletionOverThousandsOfFiles(t *testing.T) {
	p := newCompletionProject(t, map[string]string{"package.blood": "Package { name: \"big\" }\n"})
	folder := filepath.Join(p.root, "src")
	if err := os.Mkdir(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	for i := range maxIndexedFiles + 50 {
		text := fmt.Sprintf("namespace big.n%d\n/// Number %d.\npub struct S%d { value: u64 }\npub fn S%d.get(s: S%d) -> u64 { s.value }\n", i, i, i, i, i)
		if err := os.WriteFile(filepath.Join(folder, fmt.Sprintf("f%04d.blood", i)), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	started := time.Now()
	want(t, p.at("src/main.blood", "namespace big\nfn f() { big.n3999.| }\n", nil), "S3999")
	first := time.Since(started)
	if len(p.index.files) != maxIndexedFiles {
		t.Errorf("files read = %d", len(p.index.files))
	}
	p.index.rescan = time.Hour
	started = time.Now()
	p.at("src/main.blood", "namespace big\nfn f(s: big.n7.S7) { s.| }\n", nil)
	next := time.Since(started)
	t.Logf("first %v, next %v", first, next)
	if first > 10*time.Second || next > time.Second { // generous: CI machines under load
		t.Errorf("too slow: first %v, next %v", first, next)
	}
}

// The grammar of the editor and completion must know the same words.
func TestKeywordsMatchTheEditorGrammar(t *testing.T) {
	content, err := os.ReadFile("../../../../frontend/src/components/code-studio/codeStudioBloodLanguage.ts")
	if err != nil {
		t.Fatal(err)
	}
	grammar := map[string]bool{}
	for _, list := range regexp.MustCompile(`(?m)^  (?:declarations|control|scalars): (\[.*\]),$`).FindAllSubmatch(content, -1) {
		var words []string
		if err := json.Unmarshal([]byte(strings.ReplaceAll(string(list[1]), "'", `"`)), &words); err != nil {
			t.Fatal(err)
		}
		for _, word := range words {
			grammar[word] = true
		}
	}
	for word := range grammar {
		if !bloodKeywords[word] && !bloodScalars[word] {
			t.Errorf("%s is only in the grammar", word)
		}
	}
	if len(grammar) != len(bloodKeywords)+len(bloodScalars) {
		t.Errorf("%d words in the grammar, %d here", len(grammar), len(bloodKeywords)+len(bloodScalars))
	}
}

// A live template gives the definition it promises, also before its fields are filled in.
func TestLiveTemplatesAreDefinitions(t *testing.T) {
	content, err := os.ReadFile("../../../../frontend/src/components/ide/languages/blood/liveTemplates.ts")
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[string]string{"fn": "fn", "pfn": "fn", "test": "test", "struct": "struct", "enum": "enum", "impl": "impl", "trait": "trait", "main": "fn"}
	templates := regexp.MustCompile(`abbreviation: '(\w+)'.* body: '(.*)' \}`).FindAllSubmatch(content, -1)
	if len(templates) != 10 {
		t.Fatalf("%d templates", len(templates))
	}
	field := regexp.MustCompile(`\$([A-Z_]+)\$`)
	for _, template := range templates {
		abbreviation, body := string(template[1]), strings.NewReplacer(`\n`, "\n", `\t`, "\t").Replace(string(template[2]))
		body = strings.ToLower(field.ReplaceAllString(strings.ReplaceAll(body, "$END$", ""), "$1"))
		items := readSource(body + "\nfn after() {}\n").definitions()
		if kind := kinds[abbreviation]; kind != "" && (items[0].Kind != kind || items[0].Name == "") || items[len(items)-1].Name != "after" {
			t.Errorf("%s: %+v", abbreviation, items)
		}
	}
}

func TestWindowsLineEndings(t *testing.T) {
	p := shopProject(t)
	text := strings.ReplaceAll(cartSource+"fn f(l: Line) {\n    let m = Line.new(\"\")\n    m.sk|\n}\n", "\n", "\r\n")
	wantExactly(t, p.at("src/cart.blood", text, nil), "sku")
}

// A folder without Blood files is not searched again at every key.
func TestEmptyProjectIsScannedOnce(t *testing.T) {
	p := newCompletionProject(t, nil)
	p.index.rescan = time.Hour
	path := filepath.Join(p.root, "main.blood")
	p.index.namesFor(t.Context(), path, nil)
	first := p.index.scanned
	p.index.namesFor(t.Context(), path, nil)
	if p.index.scanned != first {
		t.Error("scanned twice")
	}
}
