package blood

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/lsp"
)

// countdown is a context that is cancelled after a number of checks, so a test stops a scan half way.
type countdown struct {
	context.Context
	left int
}

func (c *countdown) Err() error {
	if c.left--; c.left < 0 {
		return context.Canceled
	}
	return nil
}

func link(t *testing.T, target, name string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, name); err != nil {
		t.Skipf("no symbolic links here: %v", err)
	}
}

func TestLinksAreNotFollowed(t *testing.T) {
	outside := t.TempDir()
	writeProjectFile(t, outside, "secret.blood", "namespace secret\npub fn leaked() {}\n")
	writeProjectFile(t, outside, "package.blood", "Package { name: \"dep\" }\n")
	p := newCompletionProject(t, map[string]string{
		"package.blood":  "Package {\n  name: \"app\"\n  deps: [\n    Dep { name: \"dep\" }\n  ]\n}\n",
		"lib/code.blood": "namespace inside\npub fn kept() {}\n",
	})
	link(t, filepath.Join(outside, "secret.blood"), filepath.Join(p.root, "src", "linked.blood"))
	link(t, filepath.Join(outside, "package.blood"), filepath.Join(p.root, "lib", "package.blood"))
	items := p.at("src/main.blood", "namespace app\nfn f() { | }\n", nil)
	want(t, items, "-secret", "-secret.leaked", "inside.kept") // lib is no package: its files belong to app
	if folder := packageFolder(p.root, filepath.Join(p.root, "lib", "code.blood")); folder != p.root {
		t.Errorf("a linked manifest makes a package: %s", folder)
	}
}

func TestACancelledRescanKeepsWhatWasRead(t *testing.T) {
	files := map[string]string{"package.blood": "Package { name: \"app\" }\n"}
	for name := range strings.FieldsSeq("a b c d e f g h") {
		files[name+".blood"] = "namespace app\nfn " + name + "() {}\n"
	}
	p := newCompletionProject(t, files)
	path := filepath.Join(p.root, "main.blood")
	p.index.namesFor(t.Context(), path, nil)
	kept := len(p.index.parsed)
	if kept != 8 {
		t.Fatalf("parsed = %d", kept)
	}
	if files := p.index.namesFor(&countdown{t.Context(), 4}, path, nil); files != nil {
		t.Error("a cancelled scan answered")
	}
	if len(p.index.parsed) != kept {
		t.Errorf("parsed = %d after a cancelled scan, want %d", len(p.index.parsed), kept)
	}
}

func TestMovingBetweenPackagesKeepsBoth(t *testing.T) {
	p := newCompletionProject(t, map[string]string{
		"a/package.blood": "Package {\n  name: \"a\"\n  deps: [\n    Dep { name: \"b\" }\n  ]\n}\n", "a/a.blood": "namespace a\nfn one() {}\n",
		"b/package.blood": "Package { name: \"b\" }\n", "b/b.blood": "namespace b\nfn two() {}\npriv fn three() {}\n",
	})
	first, second := filepath.Join(p.root, "a", "main.blood"), filepath.Join(p.root, "b", "main.blood")
	a := p.index.namesFor(t.Context(), first, nil)
	b := p.index.namesFor(t.Context(), second, nil)
	if len(a) != 2 || len(b) != 1 || len(b[0].definitions) != 3 {
		t.Fatalf("a = %+v, b = %+v", a, b)
	}
	if again := p.index.namesFor(t.Context(), first, nil); &again[0].definitions[0] != &a[0].definitions[0] || &again[1].definitions[0] != &a[1].definitions[0] {
		t.Error("the files of the first package were parsed again")
	}
	if again := p.index.namesFor(t.Context(), second, nil); &again[0].definitions[0] != &b[0].definitions[0] {
		t.Error("the files of the second package were parsed again")
	}
}

func TestOldFilesMakeRoomForNewOnes(t *testing.T) {
	scan := &diskScan{number: 2, parsed: map[string]indexedFile{"old": {scan: 1}, "new": {scan: 2}, "last": {scan: 2}}}
	scan.trim(2)
	if _, old := scan.parsed["old"]; old || len(scan.parsed) != 2 {
		t.Errorf("parsed = %v", scan.parsed)
	}
}

func TestWaitingForAnotherRequestCanBeCancelled(t *testing.T) {
	p := shopProject(t)
	p.index.lock <- struct{}{}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	if files := p.index.namesFor(ctx, filepath.Join(p.root, "src", "main.blood"), nil); files != nil {
		t.Error("answered without the lock")
	}
}

func TestHugeFilesAreNotRead(t *testing.T) {
	p := newCompletionProject(t, map[string]string{"huge.blood": "namespace huge\nfn big() {}\n" + strings.Repeat("// x\n", maxSourceBytes/5)})
	want(t, p.at("main.blood", "namespace app\nfn f() { | }\n", nil), "-huge", "f")
	if items := p.at("main.blood", "namespace app\nfn f() { | }\n"+strings.Repeat("// x\n", maxSourceBytes/5), nil); items != nil {
		t.Errorf("a huge document: %d items", len(items))
	}
	open := map[string]string{"opened.blood": "namespace opened\nfn big() {}\n" + strings.Repeat("// x\n", maxSourceBytes/5)}
	want(t, p.at("main.blood", "namespace app\nfn f() { | }\n", open), "-opened")
}

// Code that closes nothing is what a broken file looks like. The time must follow the size: with any search
// repeated from every line, each of these takes minutes.
func TestUnclosedCodeIsReadInLinearTime(t *testing.T) {
	const size = 100_000
	p := newCompletionProject(t, nil)
	for _, piece := range []string{
		"x is .S(", "x is .S(\n", "@a(", "@a(\n", "@a(b)\n", "@a\n", "pub\n", "priv ", "{", "{\n", "[", "[\n", "(", "<", "a<", "let a: b<\n", "let a: b<", "let a = ", "let (a, ",
		"fn a(", "fn a(\n", " fn a(\n", "fn a<\n", "fn a() {\n", "struct S {\n", "struct S { a: b<", "trait T { fn a(", "trait T {\n fn a() ->\n", "impl (\n", "impl T for S {\n", "enum E { A(\n",
		"\"${", "\"${\n", "\"${\"", "\"${a(", "\"", "\"\n", "\"\"\"\n", "\"${\"\"\"\n", "r#\"", "\"${r\"", "\"${r#\"\n", "r\"\n", "'", "'\\", "$", "// a\n", "/// a\n", "#\n",
		"=> ", "a => ", ".A(a) => ", ") => ", "} => ", "match x {\n", "match x { a if ", "a if ", "for a ", "for a in ", "loop (", "loop (a: b = ", "if x is .S(a) &&\n", "\n", " \n", "}", ")", ">", "x is .S(a) ", "x is .S(x is .S(",
		"fn a() -> ", "fn a() needs { ", "fn a() requires ", "fn a() -> b requires a == ", "const A: b<\n", "const A: (\n", "a.b.", "namespace a\n", "trait T {\n/// a\n",
	} {
		for _, before := range []string{"", "fn f() {\n"} {
			text := before + strings.Repeat(piece, size/len(piece))
			started := time.Now()
			line := strings.Count(text, "\n")
			p.index.complete(t.Context(), lsp.CompletionRequest{Path: filepath.Join(p.root, "a.blood"), Text: text,
				Position: lsp.Position{Line: line, Character: len(text) - strings.LastIndexByte(text, '\n') - 1}})
			here := readSource(text)
			items := here.definitions()
			if len(items) > 0 {
				here.bindingsAt(items[0], len(text))
			}
			if spent := time.Since(started); spent > 2*time.Second {
				t.Errorf("%q after %q: %v for %d KB", piece, before, spent, len(text)/1000)
			}
		}
	}
}
