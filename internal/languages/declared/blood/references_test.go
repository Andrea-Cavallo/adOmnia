package blood

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/lsp"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/process/proctest"
)

// bloodCallersEnv names the folder where the tests put the answer of `blood --json show --callers`: the files
// out, err and code. The fake writes there the folder it ran in and its arguments.
const bloodCallersEnv = "ADOMNIA_BLOOD_CALLERS"

func fakeBloodCallers(arguments []string) int {
	folder := os.Getenv(bloodCallersEnv)
	directory, _ := os.Getwd()
	if os.WriteFile(filepath.Join(folder, "ran"), []byte(directory+"\n"+strings.Join(arguments, "\n")), 0o600) != nil {
		return 99
	}
	output, _ := os.ReadFile(filepath.Join(folder, "out"))
	problems, _ := os.ReadFile(filepath.Join(folder, "err"))
	fmt.Print(string(output))
	fmt.Fprint(os.Stderr, string(problems))
	code, _ := os.ReadFile(filepath.Join(folder, "code"))
	exit, _ := strconv.Atoi(string(code))
	return exit
}

// referencesProject is a project whose compiler is the test binary.
type referencesProject struct {
	*completionProject
	unit, answer string
}

func newReferencesProject(t *testing.T, files map[string]string) *referencesProject {
	t.Helper()
	p := &referencesProject{completionProject: newCompletionProject(t, files), answer: t.TempDir()}
	p.unit = p.root
	t.Setenv(bloodHelperEnv, "1")
	t.Setenv(bloodCallersEnv, p.answer)
	return p
}

func (p *referencesProject) answers(code int, output, problems string) {
	p.t.Helper()
	for name, content := range map[string]string{"out": output, "err": problems, "code": strconv.Itoa(code)} {
		writeProjectFile(p.t, p.answer, name, content)
	}
}

type hit struct {
	name, file string
	line       int
}

// report is the JSON of render_callers for one name.
func report(target string, hits ...hit) string {
	callers := make([]string, len(hits))
	for i, h := range hits {
		file, _ := json.Marshal(h.file)
		callers[i] = fmt.Sprintf(`{"name":%q,"binding":%q,"kind":"fn","file":%s,"line":%d,"depth":1}`, h.name, h.name, file, h.line)
	}
	return fmt.Sprintf(`{"target":%q,"binding":%q,"mode":"direct","edges":"all","count":%d,"callers":[%s]}`+"\n", target, target, len(hits), strings.Join(callers, ","))
}

// ask saves text, without its cursor |, as file and looks for the usages of what is under the cursor.
func (p *referencesProject) ask(file, text string) ([]lsp.Location, error) {
	p.t.Helper()
	cursor := strings.LastIndex(text, "|")
	if cursor < 0 {
		p.t.Fatalf("no cursor in %q", text)
	}
	before, after := text[:cursor], text[cursor+1:]
	writeProjectFile(p.t, p.root, file, before+after)
	return p.find(p.t.Context(), file, before, after)
}

func (p *referencesProject) find(ctx context.Context, file, before, after string) ([]lsp.Location, error) {
	line := before[strings.LastIndexByte(before, '\n')+1:]
	references := &bloodReferences{binary: testBinary(p.t), unit: p.unit, index: p.index}
	return references.find(ctx, lsp.ReferencesRequest{Path: filepath.Join(p.root, filepath.FromSlash(file)), Text: before + after,
		Position: lsp.Position{Line: strings.Count(before, "\n"), Character: len(utf16.Encode([]rune(line)))}})
}

// command is the folder and the arguments of the last run, or "" when the compiler did not run.
func (p *referencesProject) command() (directory, arguments string) {
	ran, _ := os.ReadFile(filepath.Join(p.answer, "ran"))
	directory, arguments, _ = strings.Cut(string(ran), "\n")
	return directory, strings.ReplaceAll(arguments, "\n", " ")
}

// places writes the locations as file:line:column=text, one-based as the user reads them.
func (p *referencesProject) places(locations []lsp.Location) []string {
	p.t.Helper()
	found := []string{}
	for _, location := range locations {
		path := lsp.PathFromFileURI(location.URI)
		relative, err := filepath.Rel(p.root, path)
		if err != nil {
			p.t.Fatal(err)
		}
		content, err := os.ReadFile(path)
		if err != nil {
			p.t.Fatal(err)
		}
		from, _ := lsp.OffsetForPosition(string(content), location.Range.Start)
		to, _ := lsp.OffsetForPosition(string(content), location.Range.End)
		found = append(found, fmt.Sprintf("%s:%d:%d=%s", filepath.ToSlash(relative), location.Range.Start.Line+1, location.Range.Start.Character+1, content[from:to]))
	}
	slices.Sort(found)
	return found
}

func (p *referencesProject) want(locations []lsp.Location, err error, places ...string) {
	p.t.Helper()
	if err != nil {
		p.t.Fatalf("error = %v", err)
	}
	if got := p.places(locations); !slices.Equal(got, places) {
		p.t.Errorf("got  %v\nwant %v", got, places)
	}
}

func wantProblem(t *testing.T, locations []lsp.Location, err error, parts ...string) {
	t.Helper()
	if err == nil {
		t.Fatalf("locations = %+v, want an error", locations)
	}
	for _, part := range parts {
		if !strings.Contains(err.Error(), part) {
			t.Errorf("error = %q, want %q in it", err, part)
		}
	}
}

const (
	mathSource = "namespace shop.math\n\n/// Adds.\npub fn add(a: u64, b: u64) -> u64 { a + b }\n"
	// The accents and the emoji put the UTF-16 columns apart from the bytes and the runes.
	tillSource = `namespace shop.till

const RATE: u64 = 2

/// Uses add( in its text only.
@inline
pub fn sum(x: u64) -> u64 {
    // add(1, 2)
    let note = "add(${shop.math.add(1, 2)}) è 😀"; let y = math.add(x, 1)
    print("è 😀 ${shop.math.add(y, 3)}")
    Thing { add: y }.add
}

pub fn other() -> u64 { 0 }

test "adds up" {
    assert shop.math.add(1, 2) == 3
}
`
)

func mathProject(t *testing.T) *referencesProject {
	return newReferencesProject(t, map[string]string{"package.blood": "Package { name: \"shop\" }\n", "src/math.blood": mathSource, "src/till.blood": tillSource})
}

func TestReferencesListsEveryUseInsideTheUsingDefinitions(t *testing.T) {
	p := mathProject(t)
	// The line of a definition is the one of its doc comment (fb_item_sourcemap); a test has no name to match.
	p.answers(0, report("shop.math.add", hit{"shop.till.sum", "src/till.blood", 5}, hit{"shop.till.other", "src/till.blood", 14}, hit{"shop.till~t", "src/till.blood", 16}), "")
	got, err := p.ask("src/math.blood", strings.Replace(mathSource, "add(", "a|dd(", 1))
	p.want(got, err,
		"src/math.blood:4:8=add",
		"src/till.blood:10:29=add",
		"src/till.blood:14:8=other", // the compiler says it uses add, the text does not show where
		"src/till.blood:17:22=add",
		"src/till.blood:9:33=add",
		"src/till.blood:9:65=add",
	)
	directory, arguments := p.command()
	if directory != canon(t, p.root) || arguments != "--json show --callers --kind all -- shop.math.add" {
		t.Errorf("ran %q in %q", arguments, directory)
	}
}

func TestReferencesResolvesTheNameUnderTheCursor(t *testing.T) {
	const source = `namespace shop.cart
pub struct Line { qty: u64 }
pub trait Priced { fn price(l: Self) -> u64; }
pub fn Line.new() -> Line { Line { qty: 1 } }
pub fn Line.total(l: Line) -> u64 { l.qty }
pub fn total(l: Line) -> u64 { l.total() }
`
	for cursor, name := range map[string]string{
		"pub struct Li|ne": "shop.cart.Line", "pub fn Line.tot|al(": "shop.cart.Line.total", "pub fn Li|ne.total(": "shop.cart.Line",
		"pub fn tot|al(": "shop.cart.total", "{ l.tot|al() }": "shop.cart.Line.total", "-> Line| { Line": "shop.cart.Line", "pub trait |Priced": "shop.cart.Priced",
	} {
		t.Run(cursor, func(t *testing.T) {
			p := newReferencesProject(t, map[string]string{"package.blood": "Package { name: \"shop\" }\n"})
			p.answers(0, report(name), "")
			text := strings.Replace(source, strings.Replace(cursor, "|", "", 1), cursor, 1)
			got, err := p.ask("src/cart.blood", text)
			if err != nil || len(got) == 0 {
				t.Fatalf("got %v, %v", got, err)
			}
			if _, arguments := p.command(); !strings.HasSuffix(arguments, " "+name) {
				t.Errorf("ran %q", arguments)
			}
		})
	}
}

// The compiler leaves out the definition that uses itself (k2_graph_add), and a method of another type is not a use.
func TestReferencesOfAMethodIncludeRecursion(t *testing.T) {
	p := newReferencesProject(t, map[string]string{"package.blood": "Package { name: \"shop\" }\n",
		"src/use.blood": "namespace shop.use\npub fn all(l: shop.cart.Line, c: shop.cart.Cart) -> u64 {\n    l.total() + Cart.total(c) + shop.cart.Line.total(l) + total\n}\n"})
	p.answers(0, report("shop.cart.Line.total", hit{"shop.use.all", "src/use.blood", 2}), "")
	got, err := p.ask("src/cart.blood", "namespace shop.cart\npub struct Line { next: u64 }\npub fn Line.tot|al(l: Line) -> u64 { l.total() }\n")
	p.want(got, err, "src/cart.blood:3:13=total", "src/cart.blood:3:39=total", "src/use.blood:3:48=total", "src/use.blood:3:7=total")
}

// A place whose type is known to be another one is not a use; what is not known stays, because the compiler
// says that the definition uses the target somewhere.
func TestReferencesOfAMethodFollowTheTypeOfTheReceiver(t *testing.T) {
	const cart = `namespace shop
pub struct Line { total: u64, qty: u64 }
pub struct Cart { total: u64, line: Line }
pub trait Priced { fn price(l: Self) -> u64; }
type Row = Line
pub fn Line.total(l: Line) -> u64 { 1 }
pub fn Cart.total(c: Cart) -> u64 { 2 }
`
	for name, test := range map[string]struct {
		code string
		uses []string
	}{
		"another type":          {"fn all(l: Line, c: Cart) -> u64 { l.total() + c.total() + c.total }", []string{"8:37"}},
		"a field of the type":   {"fn all(l: Line) -> u64 { l.total + l.total() }", []string{"8:38"}},
		"through a field":       {"fn all(c: Cart) -> u64 { c.line.total() + c.total() }", []string{"8:33"}},
		"built in the function": {"fn all() { let c = Cart { total: 1 }\n    let l: Line = make()\n    c.total() + l.total()\n}", []string{"10:19"}},
		"type of the language":  {"fn all(s: str, l: Line) { s.total() + l.total() }", []string{"8:41"}},
		"unknown types":         {"fn all(l: Gone) { let x = make()\n    l.total() + x.total() + make().total() + x.total\n}", []string{"9:19", "9:36", "9:48", "9:7"}},
		"alias and trait":       {"fn all(r: Row, p: Priced, c: Cart) { r.total() + p.total() + Row.total(r) + c.total() }", []string{"8:40", "8:52", "8:66"}},
		"full names":            {"fn all(l: Line) { shop.Line.total(l) + Line.total(l) + shop.Cart.total(c) }", []string{"8:29", "8:45"}},
		"variable like a type":  {"fn all(shop: Cart, l: Line) { shop.total() + l.total() }", []string{"8:48"}},
	} {
		t.Run(name, func(t *testing.T) {
			p := newReferencesProject(t, map[string]string{"package.blood": "Package { name: \"shop\" }\n"})
			p.answers(0, report("shop.Line.total", hit{"shop.all", "src/cart.blood", 8}), "")
			got, err := p.ask("src/cart.blood", strings.Replace(cart, "Line.total(l: Line)", "Line.tot|al(l: Line)", 1)+test.code+"\n")
			want := []string{"src/cart.blood:6:13=total"}
			for _, use := range test.uses {
				want = append(want, "src/cart.blood:"+use+"=total")
			}
			slices.Sort(want)
			p.want(got, err, want...)
		})
	}
}

// A method of a type of the language lives in a namespace of std.
func TestReferencesOfAStdMethod(t *testing.T) {
	p := newReferencesProject(t, map[string]string{"package.blood": "Package { name: \"shop\" }\n"})
	p.answers(0, report("std.text.len", hit{"shop.f", "src/a.blood", 3}), "")
	got, err := p.ask("src/a.blood", "namespace shop\npub struct Line { len: u64 }\nfn f(s: str, l: Line) -> u64 { s.len() + l.len + std.text.le|n(s) }\n")
	p.want(got, err, "src/a.blood:3:34=len", "src/a.blood:3:59=len")
}

// `blood show` also answers for the only public name that ends like the one it is asked (k2_show_pick).
func TestReferencesRefusesTheAnswerForAnotherName(t *testing.T) {
	p := newReferencesProject(t, map[string]string{"package.blood": "Package { name: \"shop\" }\n"})
	p.answers(0, report("other.lib.helper", hit{"other.lib.use", "src/a.blood", 1}), "")
	got, err := p.ask("src/a.blood", "fn f() { hel|per() }\n")
	wantProblem(t, got, err, "no definition named `helper`", "`other.lib.helper`")

	p.answers(0, report("shop.r#test"), "")
	got, err = p.ask("src/a.blood", "namespace shop\npub fn r#te|st() {}\n")
	p.want(got, err, "src/a.blood:2:10=test")
}

// The declaration is part of the answer wherever it is; Code Studio marks it as external.
func TestReferencesKeepADeclarationOutsideTheProject(t *testing.T) {
	outside := canon(t, t.TempDir())
	writeProjectFile(t, outside, "src/lib.blood", mathSource)
	p := mathProject(t)
	declaration := filepath.Join(outside, "src", "lib.blood")
	got, err := p.index.usages(t.Context(), p.root, usageTarget{name: "shop.math.add", file: declaration},
		callersReport{Target: "shop.math.add", Callers: []callerHit{{Name: "shop.till.sum", File: "src/till.blood", Line: 5}}})
	if err != nil || len(got) != 4 || lsp.PathFromFileURI(got[0].URI) != declaration || got[0].Range.Start.Line != 3 {
		t.Fatalf("got %+v, %v", got, err)
	}
}

// The line is all that is left when the definition of a hit cannot be found in its file.
func TestReferencesFallBackToTheReportedLine(t *testing.T) {
	const text = "namespace late\n// x\n\n    print(1)\n"
	p := newReferencesProject(t, map[string]string{"package.blood": "Package { name: \"late\" }\n", "src/late.blood": text})
	path := filepath.Join(p.root, "src", "late.blood")
	for line, place := range map[int]string{4: "src/late.blood:4:5=print(1)", 90: "src/late.blood:5:1=", 0: "src/late.blood:1:1="} {
		file := p.index.savedFile(t.Context(), savedFiles{}, path)
		file.definitions = nil
		p.want(locationsAt(path, text, file.uses(callerHit{Name: "late.gone", Line: line}, "shop.math.add")), nil, place)
	}
}

func TestReferencesStopMappingWhenCancelled(t *testing.T) {
	p := mathProject(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	got, err := p.index.usages(ctx, p.root, usageTarget{name: "shop.math.add"}, callersReport{Callers: []callerHit{{File: "src/till.blood", Line: 5}}})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v, %v", got, err)
	}
}

func TestReferencesOfAPrivateNameSayItsFile(t *testing.T) {
	p := newReferencesProject(t, map[string]string{"package.blood": "Package { name: \"shop\" }\n"})
	p.answers(0, report("shop.cart.hidden"), "")
	got, err := p.ask("src/my cart.blood", "namespace shop.cart\npriv fn hid|den() {}\n")
	p.want(got, err, "src/my cart.blood:2:9=hidden")
	if _, arguments := p.command(); !strings.HasSuffix(arguments, " --kind all -- src/my cart.blood:shop.cart.hidden") {
		t.Errorf("ran %q", arguments)
	}
}

// Blood names the files from the folder of the workspace, also when it runs in a member of it.
func TestReferencesInAUnitOfAWorkspace(t *testing.T) {
	p := newReferencesProject(t, map[string]string{
		"my apps/workspace.blood":         "Workspace { members: [\"shop\", \"till\"] }\n",
		"my apps/shop/package.blood":      "Package { name: \"shop\" }\n",
		"my apps/till/package.blood":      "Package { name: \"till\" }\n",
		"my apps/till/src/my till.blood":  "namespace till\npub fn sum() -> u64 { shop.add(1, 2) }\n",
		"my apps/shop/src/deep/use.blood": "namespace shop.deep\npub fn twice() -> u64 { shop.add(1, 1) }\n",
	})
	p.unit = filepath.Join(p.root, "my apps", "shop")
	p.answers(0, report("shop.add", hit{"till.sum", "till/src/my till.blood", 2}, hit{"shop.deep.twice", `shop\src\deep\use.blood`, 2}), "")
	got, err := p.ask("my apps/shop/src/add.blood", "namespace shop\npub fn |add(a: u64, b: u64) -> u64 { a + b }\n")
	p.want(got, err, "my apps/shop/src/add.blood:2:8=add", "my apps/shop/src/deep/use.blood:2:30=add", "my apps/till/src/my till.blood:2:28=add")
	if directory, _ := p.command(); directory != canon(t, p.unit) {
		t.Errorf("ran in %q", directory)
	}
}

func TestReferencesDropsFilesOutsideTheProject(t *testing.T) {
	p := mathProject(t)
	outside := t.TempDir()
	writeProjectFile(t, outside, "secret.blood", "namespace x\nfn f() { shop.math.add() }\n")
	climbing, err := filepath.Rel(canon(t, p.root), filepath.Join(canon(t, outside), "secret.blood"))
	if err != nil {
		t.Fatal(err)
	}
	hits := []hit{{"x.f", climbing, 2}, {"x.f", filepath.Join(outside, "secret.blood"), 2}, {"std.f", "std/fs.blood", 3},
		{"p.f", "<cached pkg 0123456789ab/src/a.blood; use blood show NAME>", 1}, {"x.f", `C:\other\a.blood`, 1}, {"x.f", "", 1}}
	if runtime.GOOS != "windows" {
		if err := os.Symlink(outside, filepath.Join(p.root, "link")); err != nil {
			t.Fatal(err)
		}
		hits = append(hits, hit{"x.f", "link/secret.blood", 2})
	}
	p.answers(0, report("shop.math.add", hits...), "")
	got, err := p.ask("src/math.blood", strings.Replace(mathSource, "add(", "|add(", 1))
	p.want(got, err, "src/math.blood:4:8=add")
}

func TestReferencesShowsWhatTheCompilerSays(t *testing.T) {
	p := mathProject(t)
	source := strings.Replace(mathSource, "add(", "|add(", 1)
	for name, test := range map[string]struct {
		code             int
		output, problems string
		want             []string
	}{
		"unknown name":    {2, `{"ok":false,"error":"not_found","message":"definition ` + "`shop.math.add`" + ` has no such definition"}`, "", []string{"definition `shop.math.add` has no such definition"}},
		"compile errors":  {1, `{"route":"query-v2","ok":false,"stage":"load","diagnostics":["src/a.blood:3:4: expected an expression","src/b.blood:1:1: bad"],"defs":0}`, "", []string{"src/a.blood:3:4: expected an expression\nsrc/b.blood:1:1: bad"}},
		"missing":         {2, `{"ok":false,"count":0,"items":[],"missing":["shop.math.add"]}`, "", []string{"shop.math.add"}},
		"plain text":      {2, "", "blood: toolchain 0.0.9 is missing\n", []string{"toolchain 0.0.9 is missing"}},
		"silent failure":  {3, "", "", []string{"exit status 3"}},
		"garbage":         {0, "callers of shop.math.add: none\n", "", []string{"unexpected output of `blood show --callers`", "callers of"}},
		"nothing":         {0, "", "", []string{"unexpected output"}},
		"other JSON":      {0, `{"ok":true,"name":"add","text":"fn"}`, "", []string{"unexpected output"}},
		"truncated count": {0, `{"target":"shop.math.add","count":2,"callers":[]}`, "", []string{"unexpected output"}},
		"no callers":      {0, `{"target":"shop.math.add","count":0}`, "", []string{"unexpected output"}},
	} {
		t.Run(name, func(t *testing.T) {
			p.answers(test.code, test.output, test.problems)
			got, err := p.ask("src/math.blood", source)
			wantProblem(t, got, err, test.want...)
		})
	}
}

// CallersManyJson, and the key a staged catalog adds to every report.
func TestReferencesReadsAListOfReports(t *testing.T) {
	p := mathProject(t)
	p.answers(0, `{"ok":true,"count":1,"items":[`+strings.TrimSpace(report("shop.math.add", hit{"shop.till.other", "src/till.blood", 14}))+`],"catalog":"staged"}`, "")
	got, err := p.ask("src/math.blood", strings.Replace(mathSource, "add(", "|add(", 1))
	p.want(got, err, "src/math.blood:4:8=add", "src/till.blood:14:8=other")
}

func TestReferencesNeedsSavedFiles(t *testing.T) {
	p := mathProject(t)
	references := &bloodReferences{binary: testBinary(t), unit: p.root, index: p.index}
	got, err := references.find(t.Context(), lsp.ReferencesRequest{Path: filepath.Join(p.root, "src", "math.blood"), Text: mathSource, Position: lsp.Position{Line: 3, Character: 8}, UnsavedFiles: true})
	if err == nil || err.Error() != "Save your Blood files first: references are read from disk." {
		t.Fatalf("got %v, %v", got, err)
	}
	if directory, _ := p.command(); directory != "" {
		t.Error("the compiler ran on old files")
	}
}

func TestReferencesStopsTheWholeProcessTree(t *testing.T) {
	for name, limit := range map[string]time.Duration{"timeout": 300 * time.Millisecond, "cancel": time.Minute} {
		t.Run(name, func(t *testing.T) {
			p := mathProject(t)
			child := filepath.Join(t.TempDir(), "child")
			references := &bloodReferences{binary: scriptedBlood(t, "/bin/sleep 60 &\necho $! > '"+child+"'\nwait"), unit: p.root, index: p.index, limit: limit}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if name == "cancel" {
				time.AfterFunc(300*time.Millisecond, cancel)
			}
			started := time.Now()
			_, err := references.find(ctx, lsp.ReferencesRequest{Path: filepath.Join(p.root, "src", "math.blood"), Text: mathSource, Position: lsp.Position{Line: 3, Character: 8}})
			if name == "cancel" && !errors.Is(err, context.Canceled) || name == "timeout" && (err == nil || !strings.Contains(err.Error(), "did not answer")) {
				t.Errorf("error = %v", err)
			}
			if elapsed := time.Since(started); elapsed > 10*time.Second {
				t.Errorf("stopping took %s", elapsed)
			}
			content, err := os.ReadFile(child)
			if err != nil {
				t.Fatal(err)
			}
			if pid, _ := strconv.Atoi(strings.TrimSpace(string(content))); !endsSoon(pid) {
				t.Errorf("the child %d is still running", pid)
			}
		})
	}
}

// endsSoon waits for a process. On Linux one that nobody collected yet (a zombie) has ended too; elsewhere the
// system collects the orphans at once.
func endsSoon(pid int) bool {
	for range 50 {
		state, _ := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
		if !proctest.Alive(pid) || strings.Contains(string(state), ") Z ") {
			return true
		}
		time.Sleep(50 * time.Millisecond)
	}
	return false
}

func TestReferencesOfALocalVariable(t *testing.T) {
	for name, test := range map[string]struct {
		text   string
		places []string
	}{
		"parameter": {"namespace shop\npub fn f(qty: u64, è: str) -> u64 {\n    // qty\n    let l = Line { qty: qt|y }\n    l.qty + qty\n}\npub fn g(qty: u64) {}\n",
			[]string{"2:10=qty", "4:25=qty", "5:13=qty"}},
		"from the declaration": {"namespace shop\npub fn f() -> u64 {\n    let to|t: u64 = 1\n    tot + 1\n}\n", []string{"3:9=tot", "4:5=tot"}},
		"in strings":           {"namespace shop\npub fn f(na|me: str) -> str { \"è $name $$name $names ${name}\" + r\"$name\" }\n", []string{"2:10=name", "2:34=name", "2:55=name"}},
		"match on one line":    {"namespace shop\npub fn f(o: Option<u64>) -> u64 { match o { .Some(v) => |v, .None => 0 } }\n", []string{"2:51=v", "2:57=v"}},
		"loop":                 {"namespace shop\npub fn f(n: u64) -> u64 {\n    loop (i: u64 = 0) {\n        if |i > n { break i } else { continue(i + 1) }\n    }\n}\n", []string{"3:11=i", "4:12=i", "4:26=i", "4:46=i"}},
		"or":                   {"namespace shop\nfn f(a: bool, b: bool) -> bool { b || a || |a }\n", []string{"2:39=a", "2:44=a", "2:6=a"}},
		"closure":              {"namespace shop\ntest \"t\" {\n    v.retain { x => |x % 2 == 0 }\n    v.each { (y: u64) -> u64 => y }\n}\n", []string{"3:16=x", "3:21=x"}},
		"guarded arm":          {"namespace shop\npub fn f(o: Option<u64>) -> u64 {\n    match o {\n        .Some(v) if v > 1 => |v\n        .None => 0\n    }\n}\n", []string{"4:15=v", "4:21=v", "4:30=v"}},
		"guard on its line":    {"namespace shop\npub fn f(o: Option<u64>) -> u64 {\n    match o {\n        .Some(v)\n            if v > 1 => |v\n        .None => 0\n    }\n}\n", []string{"4:15=v", "5:16=v", "5:25=v"}},
		"filtered list":        {"namespace shop\npub fn f(xs: Vec<u64>) -> u64 {\n    let rows = [i for i in xs if i > 1]\n    |rows.len()\n}\n", []string{"3:9=rows", "4:5=rows"}},
		"one layer operation":  {"namespace shop\nlayer A: B {\n    fn one(path: str) -> str { |path }\n    fn two(path: str) -> str { path }\n}\n", []string{"3:12=path", "3:32=path"}},
	} {
		t.Run(name, func(t *testing.T) {
			p := newReferencesProject(t, map[string]string{"package.blood": "Package { name: \"shop\" }\n"})
			got, err := p.ask("src/a.blood", test.text)
			places := make([]string, len(test.places))
			for i, place := range test.places {
				places[i] = "src/a.blood:" + place
			}
			p.want(got, err, places...)
			if directory, _ := p.command(); directory != "" {
				t.Error("the compiler ran for a local variable")
			}
		})
	}
}

// What cannot be told apart is said, never guessed, and the compiler is not asked about another name.
func TestReferencesRefusesWhatItCannotTell(t *testing.T) {
	const source = "namespace shop\npub fn rate() -> u64 { 1 }\npub enum Kind { Cash, Card { tip: u64 } }\npub struct Line { qty: u64 }\npub trait Priced { fn price(l: Self) -> u64; }\n"
	for name, test := range map[string]struct{ text, want string }{
		"shadowed":              {"fn f() { let a = 1; let a = |a + 1 }", "more than once"},
		"old closure":           {"fn f(a: u64) -> u64 { g(|x, a| |a) }", "declare it again"},
		"variant with fields":   {"fn f(tip: u64) { if k is .Card { tip } { g(t|ip) } }", "declare it again"},
		"two guarded arms":      {"fn f(o: Kind) -> u64 { match o {\n .A(x) if x > 1 => x\n .B(x) if x > 2 => |x\n} }", "more than once"},
		"two blocks":            {"fn f() { if x { let a = 1 } else { let |a = 2 } }", "more than once"},
		"also a definition":     {"fn f(rate: u64) -> u64 { ra|te }", "also the name of a definition"},
		"value of unknown type": {"fn f() { let a = make()\n    a.rat|e() }", "rate"},
		"call chain":            {"fn f() { make().rat|e() }", "rate"},
		"short variant":         {"fn f() { g(.Ca|sh) }", "Cash"},
		"field":                 {"fn f(l: Line) -> u64 { l.q|ty }", "`shop.Line`"},
		"variant":               {"fn f() { g(Kind.Ca|sh) }", "`shop.Kind`"},
		"operation":             {"fn f() { shop.Priced.pri|ce(1) }", "`shop.Priced`"},
		"field label":           {"fn f() { Line { qt|y: 1 } }", "qty"},
		"string":                {"fn f() { \"ra|te\" }", "on a name"},
		"comment":               {"// ra|te", "on a name"},
		"keyword":               {"f|n f() {}", "on a name"},
		"number":                {"const A: u64 = 1|2", "on a name"},
		"attribute":             {"@inl|ine fn f() {}", "on a name"},
		"scalar type":           {"fn f(x: u6|4) {}", "on a name"},
		"blank":                 {"\n |\n", "on a name"},
	} {
		t.Run(name, func(t *testing.T) {
			p := newReferencesProject(t, map[string]string{"package.blood": "Package { name: \"shop\" }\n"})
			got, err := p.ask("src/a.blood", source+test.text)
			wantProblem(t, got, err, test.want)
			if directory, _ := p.command(); directory != "" {
				t.Error("the compiler ran")
			}
		})
	}
	for cursor, want := range map[string]string{"fn pr|ice(": "`shop.Priced`", "{ q|ty: u64": "`shop.Line`", "Kind { Ca|sh": "`shop.Kind`"} {
		p := newReferencesProject(t, map[string]string{"package.blood": "Package { name: \"shop\" }\n"})
		got, err := p.ask("src/a.blood", strings.Replace(source, strings.Replace(cursor, "|", "", 1), cursor, 1))
		wantProblem(t, got, err, want)
	}
}

// A name adOmnia does not find is the compiler's to explain.
func TestReferencesAsksTheCompilerAboutAnUnknownName(t *testing.T) {
	p := newReferencesProject(t, map[string]string{"package.blood": "Package { name: \"shop\" }\n"})
	p.answers(2, `{"ok":false,"error":"not_found","message":"no such definition"}`, "")
	for text, name := range map[string]string{"namespace shop.a\nfn f() { mis|sing() }": "shop.a.missing", "namespace shop.a\nfn f() { shop.b.mis|sing() }": "shop.b.missing"} {
		got, err := p.ask("src/a.blood", text)
		wantProblem(t, got, err, "no such definition")
		if _, arguments := p.command(); !strings.HasSuffix(arguments, " "+name) {
			t.Errorf("ran %q", arguments)
		}
	}
}

func TestServerSpecAnswersReferences(t *testing.T) {
	requireNoBloodToolchain(t)
	scripted := scriptedBlood(t, "echo '"+strings.TrimSpace(report("shop.math.add"))+"'")
	t.Setenv("PATH", filepath.Dir(scripted)+string(os.PathListSeparator)+os.Getenv("PATH"))
	root := canon(t, t.TempDir())
	writeProjectFile(t, root, "lib/package.blood", "Package { name: \"shop\" }\n")
	writeProjectFile(t, root, "lib/src/math.blood", mathSource)
	spec, err := New().(adapter).UnitServerSpec(root, filepath.Join(root, "lib"), t.TempDir())
	if err != nil || spec.ReferencesFallback == nil {
		t.Fatalf("spec = %+v, %v", spec, err)
	}
	got, err := spec.ReferencesFallback(t.Context(), lsp.ReferencesRequest{Path: filepath.Join(root, "lib", "src", "math.blood"), Text: mathSource, Position: lsp.Position{Line: 3, Character: 8}})
	if err != nil || len(got) != 1 {
		t.Fatalf("got %v, %v", got, err)
	}
}

// Every position of a real file, also cut short as while typing, gives an answer or a message.
func TestUsageTargetNeverPanics(t *testing.T) {
	content, err := os.ReadFile("testdata/tour.blood")
	if err != nil {
		t.Fatal(err)
	}
	p := newReferencesProject(t, map[string]string{"package.blood": "Package { name: \"tour\" }\n"})
	path := filepath.Join(p.root, "src", "tour.blood")
	p.index.rescan = time.Hour
	for offset := 0; offset <= len(content); offset += 3 {
		for _, text := range []string{string(content), string(content[:offset])} {
			target, err := p.index.targetAt(t.Context(), readSource(text), offset, path)
			if err == nil && target.name == "" || target.local != nil && len(target.local) == 0 {
				t.Fatalf("offset %d: %+v, %v", offset, target, err)
			}
		}
	}
}
